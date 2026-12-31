package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/model"
)

type BridgeSession struct {
	DeviceID string
	UserID   string
	Epoch    int64
	Out      chan bridge.Envelope
	Done     chan struct{}
	once     sync.Once
}

func (s *BridgeSession) close() {
	s.once.Do(func() { close(s.Done) })
}

type bridgeHub struct {
	mu       sync.RWMutex
	sessions map[string]*BridgeSession
	redis    *redis.Client
	wakeCh   chan string
}

func newBridgeHub(client *redis.Client) *bridgeHub {
	return &bridgeHub{
		sessions: make(map[string]*BridgeSession),
		redis:    client,
		wakeCh:   make(chan string, 128),
	}
}

func (s *Service) bridgeHub() *bridgeHub {
	s.workerRuntimeMu.Lock()
	defer s.workerRuntimeMu.Unlock()
	if s.bridge == nil {
		var rdb *redis.Client
		if s.coordinator != nil {
			rdb = s.coordinator.Redis()
		}
		s.bridge = newBridgeHub(rdb)
	}
	return s.bridge
}

func (h *bridgeHub) IsConnected(deviceID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.sessions[deviceID]
	return ok
}

func (h *bridgeHub) ConnectedEpoch(deviceID string) int64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if sess, ok := h.sessions[deviceID]; ok {
		return sess.Epoch
	}
	return 0
}

func (h *bridgeHub) Register(deviceID, userID string, epoch int64) *BridgeSession {
	sess := &BridgeSession{
		DeviceID: deviceID,
		UserID:   userID,
		Epoch:    epoch,
		Out:      make(chan bridge.Envelope, 64),
		Done:     make(chan struct{}),
	}
	h.mu.Lock()
	prev := h.sessions[deviceID]
	h.sessions[deviceID] = sess
	h.mu.Unlock()
	if prev != nil {
		prev.close()
	}
	return sess
}

func (h *bridgeHub) Unregister(sess *BridgeSession) {
	if sess == nil {
		return
	}
	h.mu.Lock()
	if current, ok := h.sessions[sess.DeviceID]; ok && current == sess {
		delete(h.sessions, sess.DeviceID)
	}
	h.mu.Unlock()
	sess.close()
}

func (h *bridgeHub) Disconnect(deviceID, reason string) {
	h.mu.Lock()
	sess := h.sessions[deviceID]
	delete(h.sessions, deviceID)
	h.mu.Unlock()
	if sess == nil {
		return
	}
	payload, _ := json.Marshal(map[string]string{"reason": reason})
	select {
	case sess.Out <- bridge.Envelope{
		Protocol:        bridge.ControlProtocolVersion,
		ConnectionEpoch: sess.Epoch,
		MessageID:       newID(),
		Type:            bridge.MsgDeviceRevoke,
		Payload:         payload,
		IssuedAt:        time.Now().UTC(),
	}:
	default:
	}
	sess.close()
}

func (h *bridgeHub) Send(deviceID string, env bridge.Envelope) bool {
	h.mu.RLock()
	sess := h.sessions[deviceID]
	h.mu.RUnlock()
	if sess == nil {
		return false
	}
	env.ConnectionEpoch = sess.Epoch
	select {
	case sess.Out <- env:
		return true
	default:
		return false
	}
}

const bridgeWakeRedisChannel = "yingce:bridge:outbox-wake:v1"

func (h *bridgeHub) NotifyOutbox(ctx context.Context, deviceID string) {
	select {
	case h.wakeCh <- deviceID:
	default:
	}
	if h.redis != nil {
		_ = h.redis.Publish(ctx, bridgeWakeRedisChannel, deviceID).Err()
	}
}

func (s *Service) OpenBridgeSession(device *model.BridgeDevice) (*BridgeSession, error) {
	now := time.Now().UTC()
	epoch, err := s.repo.BumpBridgeDeviceEpoch(device.ID, now)
	if err != nil {
		return nil, err
	}
	sess := s.bridgeHub().Register(device.ID, device.UserID, epoch)
	helloPayload, _ := json.Marshal(map[string]any{
		"deviceId":          device.ID,
		"connectionEpoch":   epoch,
		"heartbeatInterval": int(bridge.DefaultHeartbeatInterval.Seconds()),
		"protocol":          bridge.ControlProtocolVersion,
	})
	sess.Out <- bridge.Envelope{
		Protocol:        bridge.ControlProtocolVersion,
		ConnectionEpoch: epoch,
		MessageID:       newID(),
		Type:            bridge.MsgServerHello,
		Payload:         helloPayload,
		IssuedAt:        now,
	}
	s.bridgeHub().NotifyOutbox(context.Background(), device.ID)
	return sess, nil
}

func (s *Service) CloseBridgeSession(sess *BridgeSession) {
	s.bridgeHub().Unregister(sess)
}

func (s *Service) flushBridgeOutboxForDevice(deviceID string) {
	hub := s.bridgeHub()
	if !hub.IsConnected(deviceID) {
		return
	}
	rows, err := s.repo.PendingBridgeOutbox(deviceID, 20)
	if err != nil {
		slog.Warn("bridge outbox load failed", "deviceId", deviceID, "error", err)
		return
	}
	now := time.Now().UTC()
	for _, row := range rows {
		if row.ExpiresAt != nil && now.After(*row.ExpiresAt) && row.MessageType == bridge.MsgJobStartPermit {
			_ = s.repo.AckBridgeOutbox(row.ID, deviceID, now)
			s.markBridgePermitExpired(row.JobID, row.AttemptID, now)
			continue
		}
		env := bridge.Envelope{
			Protocol:  bridge.ControlProtocolVersion,
			MessageID: row.ID,
			Type:      row.MessageType,
			Payload:   json.RawMessage(row.PayloadJSON),
			IssuedAt:  row.CreatedAt,
			ExpiresAt: row.ExpiresAt,
		}
		if hub.Send(deviceID, env) {
			_ = s.repo.MarkBridgeOutboxDelivered(row.ID, now)
			// Offer and cancel stay unacked until the device replies or reconciles; permits are marked delivered on send.
			if row.MessageType == bridge.MsgJobCancel {
				_ = s.repo.AckBridgeOutbox(row.ID, deviceID, now)
			}
		}
	}
}

func (s *Service) markBridgePermitExpired(jobID, attemptID string, now time.Time) {
	_ = s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var job model.BridgeJob
		if err := tx.First(&job, "id = ?", jobID).Error; err != nil {
			return err
		}
		if job.ExecutionPhase != bridge.PhaseStartAuthorized {
			return nil
		}
		// Never claim an authorized permit did not execute; move into reconciling instead.
		_ = tx.Model(&model.BridgeJob{}).Where("id = ?", jobID).Updates(map[string]any{
			"reconcile_state": bridge.ReconcileReconciling,
			"updated_at":      now,
		}).Error
		_ = tx.Model(&model.BridgeJobAttempt{}).Where("id = ?", attemptID).Updates(map[string]any{
			"reconcile_state": bridge.ReconcileReconciling,
			"updated_at":      now,
		}).Error
		return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, attemptID, "permit_expired_reconciling", map[string]any{
			"message": "启动许可窗口到期且尚未收到回执，任务进入待核对状态（不会自动重跑）",
		}, now)
	})
}

func (s *Service) startBridgeWorker(ctx context.Context) {
	hub := s.bridgeHub()
	if hub.redis != nil {
		s.runWorkerLoop(func(workerCtx context.Context) {
			sub := hub.redis.Subscribe(workerCtx, bridgeWakeRedisChannel)
			defer sub.Close()
			ch := sub.Channel()
			for {
				select {
				case <-workerCtx.Done():
					return
				case msg, ok := <-ch:
					if !ok {
						return
					}
					if msg != nil && msg.Payload != "" {
						s.flushBridgeOutboxForDevice(msg.Payload)
					}
				}
			}
		})
	}
	s.runWorkerLoop(func(workerCtx context.Context) {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case deviceID := <-hub.wakeCh:
				s.flushBridgeOutboxForDevice(deviceID)
			case <-ticker.C:
				s.runBridgeSweep(time.Now().UTC())
			}
		}
	})
}

func (s *Service) runBridgeSweep(now time.Time) {
	// 0. Drain queued jobs for devices with free concurrency slots.
	if queuedDevs, err := s.repo.QueuedBridgeDeviceIDs(100); err == nil {
		for _, id := range queuedDevs {
			s.drainBridgeQueuedJobsForDevice(id)
		}
	}
	// 1. Flush pending outbox for any connected devices.
	if deviceIDs, err := s.repo.PendingBridgeOutboxDevices(100); err == nil {
		for _, id := range deviceIDs {
			s.flushBridgeOutboxForDevice(id)
		}
	}
	// 2. Expire timed-out local elevation waits cleanly (zero side effects occurred).
	if expired, err := s.repo.ExpiredElevationJobs(now, 50); err == nil {
		for _, job := range expired {
			_ = s.repo.WithBridgeTx(func(tx *gorm.DB) error {
				res := tx.Model(&model.BridgeJob{}).
					Where("id = ? AND execution_phase = ?", job.ID, bridge.PhaseAwaitingLocalElevation).
					Updates(map[string]any{
						"execution_phase": bridge.PhaseRejected,
						"error_reason":    bridge.ReasonElevationTimeout,
						"error_message":   "等待本机提权确认超时，任务已安全拒绝（未执行任何操作）",
						"completed_at":    now,
						"updated_at":      now,
					})
				if res.Error != nil || res.RowsAffected == 0 {
					return res.Error
				}
				_ = tx.Model(&model.BridgeJobAttempt{}).
					Where("id = ?", job.ActiveAttemptID).
					Updates(map[string]any{
						"execution_phase": bridge.PhaseRejected,
						"finished_at":     now,
						"updated_at":      now,
					}).Error
				return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, job.ActiveAttemptID, "elevation_timeout", map[string]any{
					"reason": bridge.ReasonElevationTimeout,
				}, now)
			})
		}
	}
	// 3. Mark stale in-flight attempts as reconciling (NEVER auto-retry or re-dispatch).
	stale, err := s.repo.StaleBridgeJobsForReconcile(now.Add(-bridge.OfflineAfter), 50)
	if err != nil {
		slog.Warn("stale bridge job reconcile load failed", "error", err)
	}
	for _, job := range stale {
		if s.bridgeHub().IsConnected(job.DeviceID) {
			continue
		}
		_ = s.repo.WithBridgeTx(func(tx *gorm.DB) error {
			res := tx.Model(&model.BridgeJob{}).
				Where("id = ? AND reconcile_state = ?", job.ID, bridge.ReconcileObserved).
				Updates(map[string]any{
					"reconcile_state": bridge.ReconcileReconciling,
					"updated_at":      now,
				})
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			_ = tx.Model(&model.BridgeJobAttempt{}).
				Where("id = ?", job.ActiveAttemptID).
				Updates(map[string]any{
					"reconcile_state": bridge.ReconcileReconciling,
					"updated_at":      now,
				}).Error
			return s.repo.AppendBridgeJobEventTx(tx, job.ID, job.UserID, job.ActiveAttemptID, "device_lost_reconciling", map[string]any{
				"message": "设备失联，任务结果待重连核对（不会自动重跑）",
			}, now)
		})
	}
}
