package policy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/agent/contract"
)

// SessionTransportJSONL 是会话快照的传输形态：宿主把会话 JSONL 原样交给 runtime，
// 句柄只用于识别与续接校验。
const SessionTransportJSONL = "jsonl"

// AssemblySource 是装配里与本轮身份无关的静态载荷：提示词、画像与功能开关由宿主在
// 构造装配器时给一次，Assemble 只处理随输入变化的部分（会话、技能、工具、模型覆盖）。
type AssemblySource struct {
	// Prompt / SystemPrompt 是本轮对话内容；Prompt 必须非空。
	Prompt       string
	SystemPrompt string
	// Profile / Features 是交给 runtime 的原生 JSON 载荷；非空时必须是合法 JSON。
	Profile  []byte
	Features []byte
	// DefaultModel 是调用方的模型标识；ModelOverride 为空时用它。
	DefaultModel string
}

// Assembler 是 ContextAssembler 的实现：装配会话、技能、工具与模型覆盖。
//
// 装配失败一律返回错误，不静默降级成空上下文——空上下文会让 Agent 在缺少技能或工具
// 的情况下运行，且无人知道。
type Assembler struct {
	source AssemblySource
}

// NewAssembler 按静态载荷构造装配器。
func NewAssembler(source AssemblySource) *Assembler { return &Assembler{source: source} }

// Assemble 按输入装配上下文。
func (a *Assembler) Assemble(ctx context.Context, input AssembleInput) (AssembledContext, error) {
	if a == nil {
		return AssembledContext{}, errors.New("policy: assembler is not configured")
	}
	if err := contextErr(ctx); err != nil {
		return AssembledContext{}, err
	}
	if strings.TrimSpace(input.RunID) == "" {
		return AssembledContext{}, errors.New("policy: assemble needs a run id")
	}
	if strings.TrimSpace(input.UserID) == "" {
		return AssembledContext{}, errors.New("policy: assemble needs a user id")
	}
	if strings.TrimSpace(a.source.Prompt) == "" {
		return AssembledContext{}, errors.New("policy: assemble needs a prompt")
	}
	if err := validateBudget(input.Budget); err != nil {
		return AssembledContext{}, err
	}
	if err := validateJSONPayload("profile", a.source.Profile); err != nil {
		return AssembledContext{}, err
	}
	if err := validateJSONPayload("features", a.source.Features); err != nil {
		return AssembledContext{}, err
	}
	skills, err := normalizeSkills(input.Skills)
	if err != nil {
		return AssembledContext{}, err
	}
	tools, err := normalizeTools(input.Tools)
	if err != nil {
		return AssembledContext{}, err
	}
	model, err := resolveModel(a.source.DefaultModel, input.ModelOverride)
	if err != nil {
		return AssembledContext{}, err
	}
	return AssembledContext{
		Prompt:       a.source.Prompt,
		SystemPrompt: a.source.SystemPrompt,
		Skills:       skills,
		Tools:        tools,
		Profile:      a.source.Profile,
		Features:     a.source.Features,
		Model:        model,
		Session:      NewSessionHandle(input.RunID, input.SessionJSONL),
	}, nil
}

// NewSessionHandle 按会话快照生成句柄：空快照是零值句柄（新会话）。
//
// ResumeCursor 是快照内容的摘要：续接前用它确认「要续的还是当初那份快照」，快照被换过
// 就不会静默续到另一段会话上。
func NewSessionHandle(runID, sessionJSONL string) contract.SessionHandle {
	if sessionJSONL == "" {
		return contract.SessionHandle{}
	}
	digest := sha256.Sum256([]byte(sessionJSONL))
	return contract.SessionHandle{
		Transport:    SessionTransportJSONL,
		NativeID:     runID,
		ResumeCursor: "sha256:" + hex.EncodeToString(digest[:8]),
	}
}

// resolveModel 应用任务级模型覆盖：覆盖非空则优先；覆盖与默认都空是装配失败
// （没有模型的上下文不是"空上下文"，是跑不起来）。
func resolveModel(defaultModel, override string) (string, error) {
	if override != "" {
		trimmed := strings.TrimSpace(override)
		if trimmed == "" {
			return "", errors.New("policy: model override must not be blank; omit the field to keep the default model")
		}
		return trimmed, nil
	}
	if trimmed := strings.TrimSpace(defaultModel); trimmed != "" {
		return trimmed, nil
	}
	return "", errors.New("policy: assemble needs a model")
}

// normalizeSkills 校验技能清单：每个技能必须有 ID，ID 不得重复。
func normalizeSkills(skills []SkillManifest) ([]SkillManifest, error) {
	out := make([]SkillManifest, 0, len(skills))
	seen := make(map[string]bool, len(skills))
	for index, skill := range skills {
		id := strings.TrimSpace(skill.ID)
		if id == "" {
			return nil, fmt.Errorf("policy: skill #%d has no id", index)
		}
		if seen[id] {
			return nil, fmt.Errorf("policy: duplicate skill id %q", id)
		}
		seen[id] = true
		skill.ID = id
		out = append(out, skill)
	}
	return out, nil
}

// normalizeTools 校验工具清单：每个工具必须有名字，名字不得重复（重名工具模型无法区分）。
func normalizeTools(tools []contract.ToolDescriptor) ([]contract.ToolDescriptor, error) {
	out := make([]contract.ToolDescriptor, 0, len(tools))
	seen := make(map[string]bool, len(tools))
	for index, tool := range tools {
		name := strings.TrimSpace(tool.Name)
		if name == "" {
			return nil, fmt.Errorf("policy: tool #%d has no name", index)
		}
		if seen[name] {
			return nil, fmt.Errorf("policy: duplicate tool name %q", name)
		}
		if len(tool.InputSchema) > 0 && !json.Valid(tool.InputSchema) {
			return nil, fmt.Errorf("policy: tool %q has an invalid input schema", name)
		}
		seen[name] = true
		tool.Name = name
		out = append(out, tool)
	}
	return out, nil
}

// validateBudget 拒绝负数上限：负数不是"不限制"，是配置错误。
func validateBudget(budget Budget) error {
	switch {
	case budget.MaxContextTokens < 0:
		return fmt.Errorf("policy: max context tokens must not be negative, got %d", budget.MaxContextTokens)
	case budget.MaxOutputTokens < 0:
		return fmt.Errorf("policy: max output tokens must not be negative, got %d", budget.MaxOutputTokens)
	case budget.MaxToolCalls < 0:
		return fmt.Errorf("policy: max tool calls must not be negative, got %d", budget.MaxToolCalls)
	}
	return nil
}

// validateJSONPayload 校验交给 runtime 的原生载荷：非空就必须是合法 JSON，
// 否则 runtime 会在自己那一侧炸掉，而宿主这边看不出装配出了问题。
func validateJSONPayload(label string, raw []byte) error {
	if len(raw) == 0 {
		return nil
	}
	if !json.Valid(raw) {
		return fmt.Errorf("policy: %s payload is not valid JSON", label)
	}
	return nil
}

func contextErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
