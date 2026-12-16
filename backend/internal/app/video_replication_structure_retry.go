package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

const (
	replicationMatchTimeout = 5 * time.Minute
	replicationMatchBudget  = 9 * time.Minute
)

// One transport recovery across the initial alignment and any semantic
// correction. Only this read-only analysis stage may be replayed here.
type replicationMatchSession struct {
	svc               *Service
	cfg               ecommerceProviderConfig
	projectID, system string
	images            []string
	progress          func(string, int)
	retried           bool
}

func replicationMatchConfig(cfg ecommerceProviderConfig) ecommerceProviderConfig {
	cfg.TextTimeout = replicationMatchTimeout
	cfg.TextThinkingLevel = ThinkingLevelOff
	cfg.TextMetadata = map[string]any{"source": "video-replication", "stage": "structure"}
	return cfg
}

func replicationMatchRetryable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.StatusCode {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		default:
			return false
		}
	}
	return errors.Is(err, context.DeadlineExceeded) || retryableReceiptLookup(err)
}

func (m *replicationMatchSession) request(ctx context.Context, prompt string) (VideoReplicationStructure, error) {
	for {
		var out VideoReplicationStructure
		if err := ctx.Err(); err != nil {
			return out, err
		}
		err := m.svc.videoReplicationChatJSON(ctx, m.cfg, "structure", m.projectID, m.system, prompt, m.images, nil, &out)
		if ctx.Err() != nil {
			return VideoReplicationStructure{}, ctx.Err()
		}
		if err == nil {
			return out, nil
		}
		if m.retried || !replicationMatchRetryable(err) {
			return VideoReplicationStructure{}, err
		}
		delay := max(time.Second, providerRetryAfter(err))
		// Do not start another model call if it cannot reasonably finish.
		if end, ok := ctx.Deadline(); ok && time.Until(end) < delay+30*time.Second {
			return VideoReplicationStructure{}, err
		}
		m.retried = true
		slog.Warn("video replication structure retry", "projectId", m.projectID, "delay", delay, "error", err)
		if m.progress != nil {
			m.progress("正在重新匹配素材与原片", 85)
		}
		if err := sleepContext(ctx, delay); err != nil {
			return VideoReplicationStructure{}, err
		}
	}
}
