package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// cloudAgentAnalyzeVideo 让当前 Agent 渠道模型以原生视频输入完整拆解一个画布视频。
// 与看图不同，视频帧和声音都直接交给模型，不在服务端抽帧；模型必须声明 text.references.maxVideos > 0。
func cloudAgentAnalyzeVideo(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	var args struct {
		NodeID string `json:"nodeId"`
		Prompt string `json:"prompt"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, BadAuthRequest("视频拆解参数无效：需要 nodeId 与可选 prompt")
	}
	nodeID := strings.TrimSpace(args.NodeID)
	if err := validateCloudAgentID(nodeID, "视频节点ID", 80); err != nil {
		return nil, err
	}
	s := firstCloudAgentService(services...)
	if s == nil {
		return nil, BadAuthRequest("视频拆解服务不可用")
	}
	if state == nil || s.repo == nil {
		return nil, BadAuthRequest("视频拆解缺少运行状态")
	}
	canvas, err := s.repo.CanvasProjectForUser(userID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return nil, BadAuthRequest("服务端画布内容无法解析，请先重新同步")
	}
	var node map[string]any
	for _, candidate := range creationMaps(doc["nodes"]) {
		if stringValue(candidate["id"]) == nodeID {
			node = candidate
			break
		}
	}
	if node == nil {
		return nil, BadAuthRequest("指定视频节点不在当前画布")
	}
	reference, _, err := cloudAgentMediaReference(s.repo, userID, canvas.ProjectID, node)
	if err != nil {
		return nil, err
	}
	mimeType := strings.ToLower(stringValue(reference["mimeType"]))
	if !strings.HasPrefix(mimeType, "video/") {
		return nil, BadAuthRequest("该节点不是就绪的视频资源，无法用原生视频模型拆解")
	}
	bytes, _ := reference["bytes"].(int64)
	limits, err := s.cloudAgentVideoReferences(state.Request)
	if err != nil {
		return nil, err
	}
	if limits.MaxVideoBytes > 0 && bytes > limits.MaxVideoBytes {
		return nil, BadAuthRequest("视频文件超过当前模型大小限制")
	}
	providerCfg, err := s.resolveProviderConfig(providerConfig{
		ChannelID:       state.Request.ChannelID,
		ChannelModelKey: state.Request.ChannelModelKey,
		Model:           state.Request.Model,
	})
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(providerCfg.ChannelID) == "" {
		return nil, BadAuthRequest("当前 Agent 未绑定渠道模型，无法调用原生视频拆解")
	}
	channelModel, err := s.repo.ChannelModelByKey(providerCfg.ChannelID, providerCfg.ChannelModelKey)
	if err != nil || channelModel == nil {
		return nil, BadAuthRequest("当前渠道模型不可用")
	}
	capability, err := normalizedChannelModelCapability(channelModel)
	if err != nil || capability == nil {
		return nil, BadAuthRequest("当前渠道模型能力配置无效")
	}
	providerCfg.CapabilityConfig = capability
	prompt := cloudAgentVideoAnalysisPrompt(args.Prompt)
	input := canvasGenerationInput{
		Mode:             "text",
		Prompt:           prompt,
		Config:           providerCfg,
		Metadata:         map[string]any{},
		ReferenceVideos: []providerMedia{{
			ID:         nodeID,
			Name:       stringValue(node["title"]),
			Type:       mimeType,
			StorageKey: stringValue(reference["storageKey"]),
			MimeType:   mimeType,
			Bytes:      bytes,
			Width:      cloudAgentIntValue(reference["width"]),
			Height:     cloudAgentIntValue(reference["height"]),
			DurationMs: int64(cloudAgentIntValue(reference["durationMs"])),
		}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	ctx = withProtocolRegistry(ctx, s.protocolRegistry())
	if err := s.hydrateGenerationMedia(userID, &input, providerMediaHydrationPolicyFor(ctx, input)); err != nil {
		return nil, err
	}
	started := time.Now()
	result, err := runTextTask(ctx, input)
	slog.Info("cloud agent native video analysis finished", "nodeId", nodeID, "model", providerCfg.ChannelModelKey, "durationMs", time.Since(started).Milliseconds(), "error", err)
	analysisMode := "native-video"
	if err != nil {
		slog.Warn("cloud agent native video analysis failed, fallback to frames", "nodeId", nodeID, "channel", providerCfg.ChannelID, "model", providerCfg.ChannelModelKey, "error", err)
		fallbackText, fallbackErr := s.cloudAgentAnalyzeVideoByFrames(userID, reference, providerCfg, capability, args.Prompt)
		if fallbackErr != nil {
			return nil, WrapAppError(502, "视频拆解失败："+truncateRunes(fmt.Sprintf("%v；关键帧回退也失败：%v", err, fallbackErr), 300), fallbackErr)
		}
		result = map[string]any{"text": fallbackText}
		analysisMode = "frames"
	}
	text := strings.TrimSpace(stringValue(result["text"]))
	if text == "" {
		return nil, BadAuthRequest("视频模型没有返回拆解内容")
	}
	return map[string]any{
		"nodeId":       nodeID,
		"title":        stringValue(node["title"]),
		"mimeType":     mimeType,
		"durationMs":   cloudAgentIntValue(reference["durationMs"]),
		"model":        providerCfg.ChannelModelKey,
		"analysisMode": analysisMode,
		"analysis":     text,
		"note":         "这是视频拆解结果；analysisMode=frames 表示使用关键帧分析，无法确认台词、连续动作与声音。时间码以模型输出为准，引用前请结合原视频核对。",
	}, nil
}

func (s *Service) cloudAgentVideoReferences(req CloudAgentRequest) (TextReferenceConfig, error) {
	if s == nil || s.repo == nil || req.ChannelID == "" || req.ChannelModelKey == "" {
		return TextReferenceConfig{}, BadAuthRequest("视频拆解需要指定支持视频输入的渠道模型")
	}
	channelModel, err := s.repo.ChannelModelByKey(req.ChannelID, req.ChannelModelKey)
	if err != nil || channelModel == nil || normalizeCapability(channelModel.Capability) != "text" {
		return TextReferenceConfig{}, BadAuthRequest("视频拆解渠道模型不可用")
	}
	config, err := normalizedChannelModelCapability(channelModel)
	if err != nil || config == nil || config.Text == nil || config.Text.References.MaxVideos <= 0 {
		return TextReferenceConfig{}, BadAuthRequest("当前模型未声明视频输入能力；请切换到支持视频的文本模型（maxVideos > 0）")
	}
	switch strings.TrimSpace(string(channelModel.Protocol)) {
	case "chat-completion", "openai-response", "gemini-generate-content", "wagaga-gemini":
	default:
		return TextReferenceConfig{}, BadAuthRequest(fmt.Sprintf("当前模型协议 %s 不支持原生视频输入；请切换到 gem-3.8-flash 等支持视频的模型", strings.TrimSpace(string(channelModel.Protocol))))
	}
	return config.Text.References, nil
}

func cloudAgentVideoAnalysisPrompt(extra string) string {
	var builder strings.Builder
	builder.WriteString("你是专业影视/短视频脚本拆解助手。请完整观看这个视频（包含原声），不要只看封面或元数据。输出要求：\n")
	builder.WriteString("1. 视频总览：时长、画幅、题材、目标受众、核心卖点或故事。\n")
	builder.WriteString("2. 节奏与钩子：开场 3 秒、转折点、情绪曲线、留存设计。\n")
	builder.WriteString("3. 逐镜表：Markdown 表格，列为 时间码（精确到 0.1 秒）、画面内容、景别与机位、人物动作与表情、台词/旁白、音效与音乐、转场、字幕、图片生成提示词（简体中文）、视频运动提示词（简体中文）。\n")
	builder.WriteString("图片/视频提示词必须可直接用于生成：写清主体、场景、构图、景别与机位、光线、风格、运动和时长，并与该镜内容一致；无法确认的细节明确标注不确定，不要只写剧情概括或台词。\n")
	builder.WriteString("4. 脚本结构：按段落归纳功能（钩子/铺垫/冲突/证明/行动号召），指出可复用模板。\n")
	builder.WriteString("5. 复刻建议：需要保留的关键镜头、可替换元素、拍摄与剪辑注意事项。\n")
	builder.WriteString("要求区分“原片事实”“分析判断”“翻拍建议”；无法确认的细节明确标注不确定，不要编造台词或时间码。\n")
	if strings.TrimSpace(extra) != "" {
		builder.WriteString("\n用户补充要求：\n")
		builder.WriteString(strings.TrimSpace(extra))
	}
	return builder.String()
}

func firstCloudAgentService(services ...*Service) *Service {
	for _, service := range services {
		if service != nil {
			return service
		}
	}
	return nil
}

func cloudAgentIntValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return 0
	}
}

func (s *Service) cloudAgentAnalyzeVideoByFrames(userID string, reference map[string]any, providerCfg providerConfig, capability *ModelCapabilityConfig, extra string) (string, error) {
	resourceID := strings.TrimPrefix(stringValue(reference["storageKey"]), "resource:")
	if resourceID == "" {
		return "", BadAuthRequest("视频资源缺少资源 ID")
	}
	ffmpegBin, err := renderFfmpegBinary()
	if err != nil {
		return "", err
	}
	var text string
	err = s.withDramaVideoFile(userID, resourceID, func(resource *model.Resource, input string) error {
		durationMs := probeMediaDurationMs(input)
		if durationMs <= 0 {
			durationMs = int64(cloudAgentIntValue(reference["durationMs"]))
		}
		if durationMs <= 0 {
			durationMs = 15000
		}
		width, height := cloudAgentIntValue(reference["width"]), cloudAgentIntValue(reference["height"])
		if width <= 0 {
			width = resource.Width
		}
		if height <= 0 {
			height = resource.Height
		}
		fractions := []float64{0.08, 0.28, 0.5, 0.72, 0.92}
		refs := make([]providerMedia, 0, len(fractions))
		stamps := make([]string, 0, len(fractions))
		dir, err := os.MkdirTemp("", "yingce-agent-video-frames-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		for index, fraction := range fractions {
			seconds := float64(durationMs) / 1000 * fraction
			output := filepath.Join(dir, fmt.Sprintf("frame-%d.jpg", index))
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-loglevel", "error", "-ss", fmt.Sprintf("%.3f", seconds), "-i", input, "-frames:v", "1", "-q:v", "2", "-y", output)
			out, runErr := cmd.CombinedOutput()
			cancel()
			if runErr != nil {
				return fmt.Errorf("抽取第 %d 帧失败：%s", index+1, clipText(strings.TrimSpace(string(out)), 200))
			}
			file, err := os.Open(output)
			if err != nil {
				return err
			}
			info, statErr := file.Stat()
			if statErr != nil {
				file.Close()
				return statErr
			}
			saved, uploadErr := s.UploadResourceFile(userID, fmt.Sprintf("video-frame-%d.jpg", index+1), info.Size(), "image", width, height, 0, file, fmt.Sprintf("video-frame:%s:%d", resourceID, index))
			file.Close()
			if uploadErr != nil {
				return uploadErr
			}
			refs = append(refs, providerMedia{ID: stringValue(reference["id"]), Name: fmt.Sprintf("关键帧 %d", index+1), MimeType: "image/jpeg", StorageKey: "resource:" + saved.ID, Width: width, Height: height})
			stamps = append(stamps, fmt.Sprintf("第 %d 帧 %.2fs", index+1, seconds))
		}
		prompt := cloudAgentVideoAnalysisPrompt(extra) + "\n注意：当前模型不支持原生视频输入，以下是按时间抽取的关键帧（" + strings.Join(stamps, "、") + "）。请明确说明这是关键帧分析，不要声称看到了连续动作或听到了声音；台词/旁白无法确认时标注不确定。\n"
		frameInput := canvasGenerationInput{Mode: "text", Prompt: prompt, Config: providerCfg, Metadata: map[string]any{}, ReferenceImages: refs}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		ctx = withProtocolRegistry(ctx, s.protocolRegistry())
		if err := s.hydrateGenerationMedia(userID, &frameInput, providerMediaHydrationPolicyFor(ctx, frameInput)); err != nil {
			return err
		}
		result, err := runTextTask(ctx, frameInput)
		if err != nil {
			return err
		}
		text = strings.TrimSpace(stringValue(result["text"]))
		if text == "" {
			return BadAuthRequest("关键帧分析没有返回内容")
		}
		return nil
	})
	return text, err
}
