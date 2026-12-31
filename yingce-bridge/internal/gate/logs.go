package gate

import (
	"sync"
	"sync/atomic"
	"time"
)

const maxLogEntries = 400

// LogEntry represents a single sanitized local execution or connection event for the desktop console.
type LogEntry struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`  // info | warn | error
	Source    string    `json:"source"` // wss | job | elevation | system
	JobID     string    `json:"jobId,omitempty"`
	AttemptID string    `json:"attemptId,omitempty"`
	Command   string    `json:"command,omitempty"`
	Message   string    `json:"message"`
}

// LogBuffer keeps a bounded in-memory ring of recent sanitized events.
type LogBuffer struct {
	mu      sync.Mutex
	seq     atomic.Int64
	entries []LogEntry
}

func NewLogBuffer() *LogBuffer {
	return &LogBuffer{entries: make([]LogEntry, 0, 128)}
}

func (b *LogBuffer) Add(level, source, jobID, attemptID, command, message string) {
	if b == nil {
		return
	}
	entry := LogEntry{
		ID:        b.seq.Add(1),
		Timestamp: time.Now().UTC(),
		Level:     level,
		Source:    source,
		JobID:     jobID,
		AttemptID: attemptID,
		Command:   command,
		Message:   message,
	}
	b.mu.Lock()
	if len(b.entries) >= maxLogEntries {
		copy(b.entries, b.entries[len(b.entries)-maxLogEntries+1:])
		b.entries = b.entries[:maxLogEntries-1]
	}
	b.entries = append(b.entries, entry)
	b.mu.Unlock()
}

func (b *LogBuffer) List(afterID int64, limit int) []LogEntry {
	if b == nil {
		return nil
	}
	if limit <= 0 || limit > maxLogEntries {
		limit = 200
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]LogEntry, 0, min(len(b.entries), limit))
	for _, e := range b.entries {
		if e.ID > afterID {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}
