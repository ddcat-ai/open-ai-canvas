package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type BridgeSessionGrantCreateRequest struct {
	Label            string   `json:"label"`
	ProjectID        string   `json:"projectId,omitempty"`
	CanvasID         string   `json:"canvasId,omitempty"`
	AllowedDeviceIDs []string `json:"allowedDeviceIds,omitempty"`
	AllowedRoles     []string `json:"allowedRoles,omitempty"`
	AllowedCommands  []string `json:"allowedCommands"`
	MaxJobs          int      `json:"maxJobs,omitempty"`
	TTLMinutes       int      `json:"ttlMinutes,omitempty"`
}

type BridgeSessionGrantView struct {
	model.BridgeSessionGrant
	AllowedDeviceIDs []string `json:"allowedDeviceIds,omitempty"`
	AllowedRoles     []string `json:"allowedRoles,omitempty"`
	AllowedCommands  []string `json:"allowedCommands,omitempty"`
	Active           bool     `json:"active"`
}

func buildBridgeSessionGrantView(row *model.BridgeSessionGrant, now time.Time) BridgeSessionGrantView {
	var devs, roles, cmds []string
	_ = json.Unmarshal([]byte(row.AllowedDeviceIDsJSON), &devs)
	_ = json.Unmarshal([]byte(row.AllowedRolesJSON), &roles)
	_ = json.Unmarshal([]byte(row.AllowedCommandsJSON), &cmds)
	active := row.RevokedAt == nil && now.Before(row.ExpiresAt) && row.UsedJobs < row.MaxJobs
	return BridgeSessionGrantView{
		BridgeSessionGrant: *row,
		AllowedDeviceIDs:   devs,
		AllowedRoles:       roles,
		AllowedCommands:    cmds,
		Active:             active,
	}
}

func (s *Service) CreateBridgeSessionGrant(userID string, req BridgeSessionGrantCreateRequest) (*BridgeSessionGrantView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	label := sanitizeBridgeText(req.Label, 120, "短剧跨设备会话授权")
	cmds := make([]string, 0, len(req.AllowedCommands))
	for _, c := range req.AllowedCommands {
		c = strings.TrimSpace(c)
		if bridge.IsAllowedCommand(c) && !slices.Contains(cmds, c) {
			cmds = append(cmds, c)
		}
	}
	if len(cmds) == 0 {
		return nil, kernel.BadAuthRequest("请至少选择一种允许的跨设备命令")
	}
	roles := bridge.NormalizeDeviceRoles(req.AllowedRoles)
	devs := make([]string, 0, len(req.AllowedDeviceIDs))
	for _, id := range req.AllowedDeviceIDs {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(devs, id) {
			continue
		}
		if _, err := s.repo.BridgeDeviceForUser(userID, id); err != nil {
			return nil, kernel.Forbidden("授权列表中包含无效或无权访问的设备")
		}
		devs = append(devs, id)
	}
	maxJobs := req.MaxJobs
	if maxJobs <= 0 {
		maxJobs = 20
	}
	if maxJobs > 200 {
		maxJobs = 200
	}
	ttlMin := req.TTLMinutes
	if ttlMin <= 0 {
		ttlMin = 120
	}
	if time.Duration(ttlMin)*time.Minute > bridge.SessionGrantMaxTTL {
		ttlMin = int(bridge.SessionGrantMaxTTL / time.Minute)
	}
	now := time.Now().UTC()
	devRaw, _ := json.Marshal(devs)
	roleRaw, _ := json.Marshal(roles)
	cmdRaw, _ := json.Marshal(cmds)
	row := &model.BridgeSessionGrant{
		ID:                   "brg_" + newID(),
		UserID:               userID,
		Label:                label,
		ProjectID:            strings.TrimSpace(req.ProjectID),
		CanvasID:             strings.TrimSpace(req.CanvasID),
		AllowedDeviceIDsJSON: string(devRaw),
		AllowedRolesJSON:     string(roleRaw),
		AllowedCommandsJSON:  string(cmdRaw),
		MaxJobs:              maxJobs,
		UsedJobs:             0,
		ExpiresAt:            now.Add(time.Duration(ttlMin) * time.Minute),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := s.repo.CreateBridgeSessionGrant(row); err != nil {
		return nil, err
	}
	view := buildBridgeSessionGrantView(row, now)
	return &view, nil
}

func (s *Service) ListBridgeSessionGrants(userID string) ([]BridgeSessionGrantView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	rows, err := s.repo.BridgeSessionGrantsForUser(userID, 30)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]BridgeSessionGrantView, 0, len(rows))
	for i := range rows {
		out = append(out, buildBridgeSessionGrantView(&rows[i], now))
	}
	return out, nil
}

func (s *Service) RevokeBridgeSessionGrant(userID, grantID string) error {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return err
	}
	row, err := s.repo.BridgeSessionGrantForUser(userID, strings.TrimSpace(grantID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kernel.NotFound("会话授权不存在")
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return s.repo.UpdateBridgeSessionGrantFields(row.ID, map[string]any{
		"revoked_at": now,
		"updated_at": now,
	})
}

func (s *Service) MatchAndConsumeBridgeSessionGrant(userID, projectID, canvasID, deviceID string, deviceRoles []string, command string) (*model.BridgeSessionGrant, error) {
	now := time.Now().UTC()
	rows, err := s.repo.ActiveBridgeSessionGrantsForUser(userID, now)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		g := &rows[i]
		if g.ProjectID != "" && g.ProjectID != projectID {
			continue
		}
		if g.CanvasID != "" && g.CanvasID != canvasID {
			continue
		}
		var devs, roles, cmds []string
		_ = json.Unmarshal([]byte(g.AllowedDeviceIDsJSON), &devs)
		_ = json.Unmarshal([]byte(g.AllowedRolesJSON), &roles)
		_ = json.Unmarshal([]byte(g.AllowedCommandsJSON), &cmds)
		if !slices.Contains(cmds, command) {
			continue
		}
		if len(devs) > 0 && !slices.Contains(devs, deviceID) {
			continue
		}
		if len(roles) > 0 {
			matched := false
			for _, dr := range deviceRoles {
				if slices.Contains(roles, dr) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		ok, err := s.repo.ConsumeBridgeSessionGrant(g.ID, now)
		if err != nil {
			return nil, err
		}
		if ok {
			return g, nil
		}
	}
	return nil, nil
}
