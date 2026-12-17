package dramagon

import "sync"

// OutputSnapshot 是有界输出的收集结果。
//
// Truncated=true 表示 head+tail 之外的数据已被丢弃：下游绝不能把这份快照当成
// 完整结果，更不能据此判定成功。TotalBytes 是写进来的总字节数（含被丢弃的
// 中间段），Lines 只数保留下来的 head+tail 里的换行。
type OutputSnapshot struct {
	Head       string `json:"head"`
	Tail       string `json:"tail"`
	TotalBytes int64  `json:"totalBytes"`
	Truncated  bool   `json:"truncated"`
	Lines      int    `json:"lines"`
}

// OutputSink 是有界的进程输出收集器：head 保留开头，tail 是固定容量的环形缓冲
// 保留结尾，超出 headBytes+tailBytes 的中间部分丢弃并置 Truncated。
//
// 并发安全：stdout / stderr 各有一个 sink，由各自的拷贝 goroutine 写入。
type OutputSink struct {
	mu      sync.Mutex
	headCap int
	tailCap int
	head    []byte
	tail    []byte
	tailPos int
	tailLen int
	total   int64
}

// NewOutputSink 建一个 head 保留 headBytes、tail 保留 tailBytes 的收集器。
// 负数按 0 处理。
func NewOutputSink(headBytes, tailBytes int) *OutputSink {
	if headBytes < 0 {
		headBytes = 0
	}
	if tailBytes < 0 {
		tailBytes = 0
	}
	sink := &OutputSink{headCap: headBytes, tailCap: tailBytes}
	if tailBytes > 0 {
		sink.tail = make([]byte, tailBytes)
	}
	return sink
}

// Write 实现 io.Writer：永远成功，不阻塞，也不因超出容量而报错 —— 截断由
// Snapshot().Truncated 显式表达。
func (s *OutputSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	written := len(p)
	s.total += int64(written)
	if room := s.headCap - len(s.head); room > 0 {
		take := written
		if take > room {
			take = room
		}
		s.head = append(s.head, p[:take]...)
		p = p[take:]
	}
	s.writeTail(p)
	return written, nil
}

// Snapshot 返回当前收集结果。
func (s *OutputSink) Snapshot() OutputSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	tail := s.tailBytesLocked()
	return OutputSnapshot{
		Head:       string(s.head),
		Tail:       string(tail),
		TotalBytes: s.total,
		Truncated:  s.total > int64(s.headCap+s.tailCap),
		Lines:      countNewlines(s.head) + countNewlines(tail),
	}
}

func (s *OutputSink) writeTail(p []byte) {
	if s.tailCap == 0 || len(p) == 0 {
		return
	}
	if len(p) >= s.tailCap {
		// 整段比环形缓冲还大：只留最后 tailCap 字节。
		copy(s.tail, p[len(p)-s.tailCap:])
		s.tailPos = 0
		s.tailLen = s.tailCap
		return
	}
	for len(p) > 0 {
		n := copy(s.tail[s.tailPos:], p)
		if n == 0 {
			return
		}
		p = p[n:]
		s.tailPos = (s.tailPos + n) % s.tailCap
		s.tailLen += n
		if s.tailLen > s.tailCap {
			s.tailLen = s.tailCap
		}
	}
}

// tailBytesLocked 按写入顺序还原环形缓冲。tailLen < tailCap 时还没绕回起点，
// 数据就是 tail[:tailLen]。
func (s *OutputSink) tailBytesLocked() []byte {
	if s.tailLen == 0 {
		return nil
	}
	if s.tailLen < s.tailCap {
		return s.tail[:s.tailLen]
	}
	out := make([]byte, 0, s.tailCap)
	out = append(out, s.tail[s.tailPos:]...)
	out = append(out, s.tail[:s.tailPos]...)
	return out
}

func countNewlines(body []byte) int {
	count := 0
	for _, char := range body {
		if char == '\n' {
			count++
		}
	}
	return count
}
