package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"yingce/bridge/internal/adapters"
)

type SearchArgs struct {
	Query string `json:"query"`
	TopK  int    `json:"topK,omitempty"`
}

type SearchHit struct {
	Title   string  `json:"title"`
	Snippet string  `json:"snippet"`
	Score   float64 `json:"score"`
	Source  string  `json:"source"`
}

type SearchResult struct {
	Provider string      `json:"provider"`
	Query    string      `json:"query"`
	Hits     []SearchHit `json:"hits"`
}

type IngestArgs struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Folder  string `json:"folder,omitempty"`
}

func requireLoopback(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("RAG HTTP 地址无效")
	}
	h := strings.ToLower(u.Hostname())
	if h != "127.0.0.1" && h != "localhost" && h != "::1" {
		return errors.New("为防止 SSRF，本地 RAG 服务地址仅允许本机 loopback (127.0.0.1 / localhost)")
	}
	return nil
}

func Search(ctx context.Context, cfg adapters.RAGConfig, args SearchArgs) (SearchResult, error) {
	if !cfg.Enabled {
		return SearchResult{}, errors.New("本地 RAG 知识库适配器未开启")
	}
	q := strings.TrimSpace(args.Query)
	if q == "" {
		return SearchResult{}, errors.New("检索关键词 query 不能为空")
	}
	topK := args.TopK
	if topK <= 0 {
		topK = 5
	}
	if topK > 20 {
		topK = 20
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "", "local_folder":
		return searchLocalFolders(cfg.LocalDirs, q, topK)
	case "dify":
		return searchDify(ctx, cfg, q, topK)
	case "ragflow":
		return searchRAGFlow(ctx, cfg, q, topK)
	case "http_json":
		return searchHTTPJSON(ctx, cfg, q, topK)
	default:
		return SearchResult{}, fmt.Errorf("不支持的 RAG 后端类型: %s", cfg.Provider)
	}
}

func Ingest(cfg adapters.RAGConfig, args IngestArgs) (map[string]any, error) {
	if !cfg.Enabled {
		return nil, errors.New("本地 RAG 知识库适配器未开启")
	}
	if len(cfg.LocalDirs) == 0 {
		return nil, errors.New("未配置本地知识库目录，无法写入文档")
	}
	title := strings.TrimSpace(args.Title)
	if title == "" {
		return nil, errors.New("文档标题不能为空")
	}
	var b strings.Builder
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		name = fmt.Sprintf("note-%d", time.Now().Unix())
	}
	targetDir := filepath.Clean(cfg.LocalDirs[0])
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, err
	}
	dest := filepath.Join(targetDir, name+".md")
	doc := fmt.Sprintf("# %s\n\n%s\n", title, strings.TrimSpace(args.Content))
	if err := os.WriteFile(dest, []byte(doc), 0o644); err != nil {
		return nil, err
	}
	return map[string]any{"title": title, "stored": true, "bytes": len(doc), "provider": "local_folder"}, nil
}

func tokenize(s string) []string {
	lower := strings.ToLower(s)
	out := make([]string, 0)
	seen := make(map[string]bool)
	for _, part := range strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if part != "" && !seen[part] {
			seen[part] = true
			out = append(out, part)
		}
	}
	// Also emit CJK 2-grams so Chinese scripts/notes match without external segmenters.
	runes := []rune(lower)
	for i := 0; i < len(runes)-1; i++ {
		if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
			bg := string(runes[i : i+2])
			if !seen[bg] {
				seen[bg] = true
				out = append(out, bg)
			}
		}
	}
	return out
}

func searchLocalFolders(dirs []string, query string, topK int) (SearchResult, error) {
	if len(dirs) == 0 {
		return SearchResult{Provider: "local_folder", Query: query, Hits: []SearchHit{}}, nil
	}
	terms := tokenize(query)
	hits := make([]SearchHit, 0)
	for _, dir := range dirs {
		_ = filepath.Walk(filepath.Clean(dir), func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || info.Size() > 2<<20 {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(info.Name()))
			if ext != ".md" && ext != ".txt" && ext != ".json" && ext != ".srt" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			text := string(raw)
			lower := strings.ToLower(text)
			score := 0.0
			if strings.Contains(lower, strings.ToLower(query)) {
				score += 5
			}
			firstIdx := -1
			for _, t := range terms {
				idx := strings.Index(lower, t)
				if idx >= 0 {
					score += 1
					if firstIdx < 0 || idx < firstIdx {
						firstIdx = idx
					}
				}
			}
			if score <= 0 {
				return nil
			}
			snippet := text
			if firstIdx >= 0 {
				start := max(0, firstIdx-80)
				end := min(len(text), firstIdx+220)
				snippet = text[start:end]
			}
			if len([]rune(snippet)) > 260 {
				snippet = string([]rune(snippet)[:260]) + "…"
			}
			hits = append(hits, SearchHit{
				Title:   info.Name(),
				Snippet: strings.TrimSpace(snippet),
				Score:   score,
				Source:  "local:" + info.Name(), // Never leak absolute path to cloud
			})
			return nil
		})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return SearchResult{Provider: "local_folder", Query: query, Hits: hits}, nil
}

func searchDify(ctx context.Context, cfg adapters.RAGConfig, query string, topK int) (SearchResult, error) {
	if err := requireLoopback(cfg.BaseURL); err != nil {
		return SearchResult{}, err
	}
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/v1/datasets/" + url.PathEscape(cfg.DatasetID) + "/retrieve"
	payload, _ := json.Marshal(map[string]any{
		"query":           query,
		"retrieval_model": map[string]any{"top_k": topK},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return SearchResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return SearchResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return SearchResult{}, fmt.Errorf("Dify 检索失败: HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Records []struct {
			Score   float64 `json:"score"`
			Segment struct {
				Content  string `json:"content"`
				Document struct {
					Name string `json:"name"`
				} `json:"document"`
			} `json:"segment"`
		} `json:"records"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return SearchResult{}, err
	}
	hits := make([]SearchHit, 0, len(parsed.Records))
	for _, r := range parsed.Records {
		hits = append(hits, SearchHit{
			Title:   r.Segment.Document.Name,
			Snippet: r.Segment.Content,
			Score:   r.Score,
			Source:  "dify:" + r.Segment.Document.Name,
		})
	}
	return SearchResult{Provider: "dify", Query: query, Hits: hits}, nil
}

func searchRAGFlow(ctx context.Context, cfg adapters.RAGConfig, query string, topK int) (SearchResult, error) {
	if err := requireLoopback(cfg.BaseURL); err != nil {
		return SearchResult{}, err
	}
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/api/v1/retrieval"
	payload, _ := json.Marshal(map[string]any{
		"question":    query,
		"dataset_ids": []string{cfg.DatasetID},
		"top_k":       topK,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return SearchResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return SearchResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return SearchResult{}, fmt.Errorf("RAGFlow 检索失败: HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			Chunks []struct {
				Content          string  `json:"content"`
				DocumentKeyword  string  `json:"document_keyword"`
				Similarity       float64 `json:"similarity"`
			} `json:"chunks"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return SearchResult{}, err
	}
	hits := make([]SearchHit, 0, len(parsed.Data.Chunks))
	for _, c := range parsed.Data.Chunks {
		hits = append(hits, SearchHit{
			Title:   c.DocumentKeyword,
			Snippet: c.Content,
			Score:   c.Similarity,
			Source:  "ragflow:" + c.DocumentKeyword,
		})
	}
	return SearchResult{Provider: "ragflow", Query: query, Hits: hits}, nil
}

func searchHTTPJSON(ctx context.Context, cfg adapters.RAGConfig, query string, topK int) (SearchResult, error) {
	if err := requireLoopback(cfg.BaseURL); err != nil {
		return SearchResult{}, err
	}
	payload, _ := json.Marshal(map[string]any{"query": query, "topK": topK})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL, bytes.NewReader(payload))
	if err != nil {
		return SearchResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return SearchResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return SearchResult{}, fmt.Errorf("RAG HTTP 检索失败: HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Hits []SearchHit `json:"hits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Provider: "http_json", Query: query, Hits: parsed.Hits}, nil
}
