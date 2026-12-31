package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/ecommerceskills"
)

const ecommerceCuratedPrefix = "ecommerce_curated_source."

type ecommerceCuratedState struct {
	Seed          string    `json:"seed"`
	Commit        string    `json:"commit,omitempty"`
	Manifest      string    `json:"manifest,omitempty"`
	LastCheckedAt time.Time `json:"lastCheckedAt"`
	SyncError     string    `json:"syncError,omitempty"`
	previous      string
}

func (s *Service) ecommerceCuratedStates() (map[string]ecommerceCuratedState, error) {
	rows, err := s.repo.SystemSettingsWithPrefix(ecommerceCuratedPrefix, 1000)
	if err != nil {
		return nil, err
	}
	states := make(map[string]ecommerceCuratedState, len(rows))
	for _, row := range rows {
		var state ecommerceCuratedState
		if err := json.Unmarshal([]byte(row.ValueJSON), &state); err != nil {
			return nil, fmt.Errorf("解析电商技能同步记录 %s：%w", row.Key, err)
		}
		state.previous = row.ValueJSON
		states[strings.TrimPrefix(row.Key, ecommerceCuratedPrefix)] = state
	}
	return states, nil
}

func (state ecommerceCuratedState) forSeed(seed ecommerceskills.ManagedSkill) ecommerceCuratedState {
	key := seed.SourceCommit + ":" + seed.ContentHash
	if state.Seed != key {
		return ecommerceCuratedState{Seed: key, previous: state.previous}
	}
	return state
}

func (s *Service) ecommerceCuratedSkills() ([]EcommerceManagedSkill, error) {
	states, err := s.ecommerceCuratedStates()
	if err != nil {
		return nil, err
	}
	catalog := ecommerceskills.ManagedCatalog()
	items := make([]EcommerceManagedSkill, 0, len(catalog))
	for _, seed := range catalog {
		state := states[seed.ID].forSeed(seed)
		skill := seed
		if state.Manifest != "" {
			skill, err = seed.WithSource([]byte(state.Manifest), state.Commit)
			if err != nil {
				return nil, err
			}
		}
		item := EcommerceManagedSkill{ManagedSkill: skill, AutoUpdate: true, SyncError: state.SyncError}
		if !state.LastCheckedAt.IsZero() {
			item.LastCheckedAt = state.LastCheckedAt.UTC().Format("2006-01-02 15:04 UTC")
		}
		items = append(items, item)
	}
	return items, nil
}

type ecommerceBranchHead struct {
	commit string
	err    error
}

type ecommerceSourceBatch struct {
	client   *http.Client
	heads    map[string]ecommerceBranchHead
	licenses map[string]error
}

func ecommerceSourceFile(ctx context.Context, client *http.Client, target, accept string, maxSize int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", accept)
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("GitHub 返回的文件超过 %d 字节", maxSize)
	}
	return data, nil
}

func ecommerceBranchRevision(ctx context.Context, client *http.Client, api, ref string) ecommerceBranchHead {
	body, err := ecommerceSourceFile(ctx, client, api+"/commits/"+url.PathEscape(ref), "application/vnd.github.sha", 100)
	if err != nil {
		return ecommerceBranchHead{err: err}
	}
	commit := strings.TrimSpace(string(body))
	decoded, err := hex.DecodeString(commit)
	if err != nil || len(decoded) != 20 {
		return ecommerceBranchHead{err: fmt.Errorf("GitHub 分支 %s 的提交号无效", ref)}
	}
	return ecommerceBranchHead{commit: commit}
}

func (batch ecommerceSourceBatch) refresh(ctx context.Context, seed ecommerceskills.ManagedSkill, state *ecommerceCuratedState) error {
	api := "https://api.github.com/repos/" + strings.TrimPrefix(seed.SourceURL, "https://github.com/")
	branch := api + "@" + seed.SourceRef
	head, seen := batch.heads[branch]
	if !seen {
		head = ecommerceBranchRevision(ctx, batch.client, api, seed.SourceRef)
		batch.heads[branch] = head
	}
	if head.err != nil {
		return head.err
	}
	if head.commit == state.Commit || state.Commit == "" && head.commit == seed.SourceCommit {
		return nil
	}
	licenseURL := api + "/contents/LICENSE?ref=" + head.commit
	licenseErr, checked := batch.licenses[licenseURL]
	if !checked {
		var license []byte
		license, licenseErr = ecommerceSourceFile(ctx, batch.client, licenseURL, "application/vnd.github.raw+json", 32000)
		if licenseErr == nil && !seed.AcceptsLicense(license) {
			licenseErr = fmt.Errorf("上游许可内容已变更，需复核后更新")
		}
		batch.licenses[licenseURL] = licenseErr
	}
	if licenseErr != nil {
		return licenseErr
	}
	manifest, err := ecommerceSourceFile(ctx, batch.client, api+"/contents/"+seed.SourcePath+"?ref="+head.commit, "application/vnd.github.raw+json", 32000)
	if err != nil {
		return err
	}
	if _, err := seed.WithSource(manifest, head.commit); err != nil {
		return err
	}
	state.Manifest, state.Commit = string(manifest), head.commit
	return nil
}

func (s *Service) syncEcommerceCuratedSkills(ctx context.Context, client *http.Client, now time.Time) error {
	states, err := s.ecommerceCuratedStates()
	if err != nil {
		return err
	}
	policy, err := s.ecommerceManagedSkillPolicy()
	if err != nil {
		return err
	}
	batch := ecommerceSourceBatch{client: client, heads: map[string]ecommerceBranchHead{}, licenses: map[string]error{}}
	for _, seed := range ecommerceskills.ManagedCatalog() {
		state := states[seed.ID].forSeed(seed)
		if enabled, set := policy[seed.ID]; set && !enabled || now.Sub(state.LastCheckedAt) < ecommerceSkillSyncInterval {
			continue
		}
		syncErr := batch.refresh(ctx, seed, &state)
		if err := ctx.Err(); err != nil {
			return err
		}
		state.SyncError = ""
		if syncErr != nil {
			state.SyncError = syncErr.Error()
		}
		state.LastCheckedAt = now
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if _, err := s.repo.CompareAndSwapEcommerceSkill(ecommerceCuratedPrefix+seed.ID, state.previous, string(raw)); err != nil {
			return err
		}
	}
	return nil
}
