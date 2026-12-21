package comfyui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type RunArgs struct {
	Workflow json.RawMessage `json:"workflow"`
}

type RunResult struct {
	PromptID    string `json:"promptId"`
	OutputCount int    `json:"outputCount"`
	FirstFile   string `json:"firstFile,omitempty"`
	LocalPath   string `json:"-"`
}

func requireLoopback(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("ComfyUI 地址无效")
	}
	h := strings.ToLower(u.Hostname())
	if h != "127.0.0.1" && h != "localhost" && h != "::1" {
		return errors.New("ComfyUI 适配器仅允许本机 loopback (127.0.0.1 / localhost)")
	}
	return nil
}

// RunWorkflow submits a prompt graph to loopback ComfyUI, polls until finished, and downloads the first output file.
func RunWorkflow(ctx context.Context, baseURL string, args RunArgs, downloadDir string, onProgress func(pct int, msg string)) (RunResult, error) {
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8188"
	}
	if err := requireLoopback(baseURL); err != nil {
		return RunResult{}, err
	}
	if len(args.Workflow) == 0 || !json.Valid(args.Workflow) {
		return RunResult{}, errors.New("workflow 必须为合法 JSON 对象")
	}
	base := strings.TrimRight(baseURL, "/")
	body, _ := json.Marshal(map[string]any{"prompt": args.Workflow})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/prompt", bytes.NewReader(body))
	if err != nil {
		return RunResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return RunResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return RunResult{}, fmt.Errorf("ComfyUI 提交失败: HTTP %d", resp.StatusCode)
	}
	var submitted struct {
		PromptID string `json:"prompt_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&submitted); err != nil || submitted.PromptID == "" {
		return RunResult{}, errors.New("ComfyUI 未返回 prompt_id")
	}
	if onProgress != nil {
		onProgress(15, "已提交 ComfyUI 渲染队列")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	tick := 0
	for {
		select {
		case <-ctx.Done():
			return RunResult{PromptID: submitted.PromptID}, ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}
		tick++
		if onProgress != nil && tick%2 == 0 {
			onProgress(min(85, 20+tick*3), "ComfyUI 本地算力渲染中…")
		}
		hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/history/"+url.PathEscape(submitted.PromptID), nil)
		if err != nil {
			return RunResult{PromptID: submitted.PromptID}, err
		}
		hresp, err := client.Do(hreq)
		if err != nil {
			continue
		}
		var history map[string]struct {
			Outputs map[string]struct {
				Images []struct {
					Filename  string `json:"filename"`
					Subfolder string `json:"subfolder"`
					Type      string `json:"type"`
				} `json:"images"`
			} `json:"outputs"`
		}
		_ = json.NewDecoder(hresp.Body).Decode(&history)
		_ = hresp.Body.Close()
		item, ok := history[submitted.PromptID]
		if !ok {
			continue
		}
		res := RunResult{PromptID: submitted.PromptID}
		for _, node := range item.Outputs {
			for _, img := range node.Images {
				res.OutputCount++
				if res.FirstFile == "" && downloadDir != "" {
					q := url.Values{"filename": {img.Filename}, "subfolder": {img.Subfolder}, "type": {img.Type}}
					vreq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/view?"+q.Encode(), nil)
					if err != nil {
						continue
					}
					vresp, err := (&http.Client{Timeout: 60 * time.Second}).Do(vreq)
					if err != nil || vresp.StatusCode >= 300 {
						continue
					}
					_ = os.MkdirAll(downloadDir, 0o700)
					dest := filepath.Join(downloadDir, filepath.Base(img.Filename))
					out, err := os.Create(dest)
					if err == nil {
						_, _ = io.Copy(out, vresp.Body)
						_ = out.Close()
						res.FirstFile = filepath.Base(img.Filename)
						res.LocalPath = dest
					}
					_ = vresp.Body.Close()
				}
			}
		}
		if onProgress != nil {
			onProgress(95, "ComfyUI 渲染完成")
		}
		return res, nil
	}
}
