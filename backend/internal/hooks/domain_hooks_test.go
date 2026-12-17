package hooks

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

type afterTaskCall struct {
	taskID    string
	inputJSON string
}

type fakeAfterTask struct{ calls []afterTaskCall }

func (f *fakeAfterTask) AfterTask(taskID string, inputJSON string) {
	f.calls = append(f.calls, afterTaskCall{taskID: taskID, inputJSON: inputJSON})
}

type portraitCall struct {
	userID string
	input  any
}

type fakePortrait struct {
	calls []portraitCall
	err   error
}

func (f *fakePortrait) ValidatePortraitReferences(userID string, input any) error {
	f.calls = append(f.calls, portraitCall{userID: userID, input: input})
	return f.err
}

type workbenchCall struct {
	userID string
	input  map[string]any
	prompt string
}

type fakeWorkbench struct {
	calls     []workbenchCall
	promptOut string
	err       error
}

func (f *fakeWorkbench) PrepareWorkbenchTask(userID string, input map[string]any, prompt string) (string, error) {
	f.calls = append(f.calls, workbenchCall{userID: userID, input: input, prompt: prompt})
	return f.promptOut, f.err
}

type teamCall struct {
	task   *model.Task
	teamID string
}

type fakeTeam struct {
	calls []teamCall
	err   error
}

func (f *fakeTeam) AuthorizeQueuedTask(task *model.Task, teamID string) error {
	f.calls = append(f.calls, teamCall{task: task, teamID: teamID})
	return f.err
}

// TestDomainHooksNilRegistryReturnsNoop 断言 nil Registry（宿主直接构造 Service 字面量、
// 没有走 newService 装配）时四个 For 方法都返回 Noop，且调用不 panic。
func TestDomainHooksNilRegistryReturnsNoop(t *testing.T) {
	var registry *Registry
	if registry == nil {
		t.Log("registry is nil as intended")
	}
	if got := registry.AfterTaskFor(); got == nil {
		t.Fatal("AfterTaskFor on nil Registry must return a Noop, got nil interface")
	} else if _, ok := got.(noopAfterTask); !ok {
		t.Fatalf("AfterTaskFor on nil Registry must return noopAfterTask, got %T", got)
	}
	if got := registry.PortraitFor(); got == nil {
		t.Fatal("PortraitFor on nil Registry must return a Noop, got nil interface")
	} else if _, ok := got.(noopPortrait); !ok {
		t.Fatalf("PortraitFor on nil Registry must return noopPortrait, got %T", got)
	}
	if got := registry.WorkbenchFor(); got == nil {
		t.Fatal("WorkbenchFor on nil Registry must return a Noop, got nil interface")
	} else if _, ok := got.(noopWorkbench); !ok {
		t.Fatalf("WorkbenchFor on nil Registry must return noopWorkbench, got %T", got)
	}
	if got := registry.TeamFor(); got == nil {
		t.Fatal("TeamFor on nil Registry must return a Noop, got nil interface")
	} else if _, ok := got.(noopTeam); !ok {
		t.Fatalf("TeamFor on nil Registry must return noopTeam, got %T", got)
	}

	// 调用不得 panic，且返回值符合 Noop 契约。
	registry.AfterTaskFor().AfterTask("task-nil", `{"drama_production":true}`)
	if err := registry.PortraitFor().ValidatePortraitReferences("user-nil", &struct{ Mode string }{Mode: "image"}); err != nil {
		t.Fatalf("Noop portrait validator must return nil, got %v", err)
	}
	prompt, err := registry.WorkbenchFor().PrepareWorkbenchTask("user-nil", map[string]any{"mode": "text"}, "原始提示词")
	if err != nil {
		t.Fatalf("Noop workbench preparer must return nil error, got %v", err)
	}
	if prompt != "原始提示词" {
		t.Fatalf("Noop workbench preparer must pass the prompt through unchanged, got %q", prompt)
	}
	if err := registry.TeamFor().AuthorizeQueuedTask(&model.Task{ID: "task-nil"}, "team-nil"); err != nil {
		t.Fatalf("Noop team authorizer must return nil, got %v", err)
	}
}

// TestDomainHooksZeroRegistryReturnsNoop 断言零值 Registry（装配了注册表但一个域都没注册）
// 与 nil Registry 行为一致：全部走 Noop。
func TestDomainHooksZeroRegistryReturnsNoop(t *testing.T) {
	registry := &Registry{}
	if _, ok := registry.AfterTaskFor().(noopAfterTask); !ok {
		t.Fatalf("zero Registry AfterTaskFor must return noopAfterTask, got %T", registry.AfterTaskFor())
	}
	if _, ok := registry.PortraitFor().(noopPortrait); !ok {
		t.Fatalf("zero Registry PortraitFor must return noopPortrait, got %T", registry.PortraitFor())
	}
	if _, ok := registry.WorkbenchFor().(noopWorkbench); !ok {
		t.Fatalf("zero Registry WorkbenchFor must return noopWorkbench, got %T", registry.WorkbenchFor())
	}
	if _, ok := registry.TeamFor().(noopTeam); !ok {
		t.Fatalf("zero Registry TeamFor must return noopTeam, got %T", registry.TeamFor())
	}

	registry.AfterTaskFor().AfterTask("task-zero", "{}")
	if err := registry.PortraitFor().ValidatePortraitReferences("user-zero", nil); err != nil {
		t.Fatalf("Noop portrait validator must return nil, got %v", err)
	}
	prompt, err := registry.WorkbenchFor().PrepareWorkbenchTask("user-zero", nil, "保持原样")
	if err != nil || prompt != "保持原样" {
		t.Fatalf("Noop workbench preparer must return (prompt, nil), got (%q, %v)", prompt, err)
	}
	if err := registry.TeamFor().AuthorizeQueuedTask(nil, "team-zero"); err != nil {
		t.Fatalf("Noop team authorizer must return nil even for a nil task, got %v", err)
	}
}

// TestDomainHooksPartialRegistryKeepsUnregisteredNoop 断言只注册部分域时，
// 未注册的那几个仍然走 Noop，注册的那个走真实实现。
func TestDomainHooksPartialRegistryKeepsUnregisteredNoop(t *testing.T) {
	afterTask := &fakeAfterTask{}
	registry := &Registry{AfterTask: afterTask}

	if got := registry.AfterTaskFor(); got != AfterTaskHook(afterTask) {
		t.Fatalf("registered AfterTask must be returned as-is, got %T", got)
	}
	if _, ok := registry.PortraitFor().(noopPortrait); !ok {
		t.Fatalf("unregistered Portrait must stay Noop, got %T", registry.PortraitFor())
	}
	if _, ok := registry.WorkbenchFor().(noopWorkbench); !ok {
		t.Fatalf("unregistered Workbench must stay Noop, got %T", registry.WorkbenchFor())
	}
	if _, ok := registry.TeamFor().(noopTeam); !ok {
		t.Fatalf("unregistered Team must stay Noop, got %T", registry.TeamFor())
	}

	registry.AfterTaskFor().AfterTask("task-partial", `{"drama_production":1}`)
	if len(afterTask.calls) != 1 {
		t.Fatalf("registered hook must receive exactly one call, got %d", len(afterTask.calls))
	}
}

// TestDomainHooksRegisteredImplementationsReceiveArguments 断言注册后 For 返回该实现本身，
// 且参数原样穿透到域实现、返回值原样回到调用点。
func TestDomainHooksRegisteredImplementationsReceiveArguments(t *testing.T) {
	afterTask := &fakeAfterTask{}
	portrait := &fakePortrait{err: errors.New("素材未授权")}
	workbench := &fakeWorkbench{promptOut: "改写后的提示词", err: errors.New("工作台不可用")}
	team := &fakeTeam{err: errors.New("团队授权已失效")}
	registry := &Registry{AfterTask: afterTask, Portrait: portrait, Workbench: workbench, Team: team}

	if registry.AfterTaskFor() != AfterTaskHook(afterTask) {
		t.Fatal("AfterTaskFor must return the registered implementation")
	}
	if registry.PortraitFor() != PortraitReferenceValidator(portrait) {
		t.Fatal("PortraitFor must return the registered implementation")
	}
	if registry.WorkbenchFor() != WorkbenchTaskPreparer(workbench) {
		t.Fatal("WorkbenchFor must return the registered implementation")
	}
	if registry.TeamFor() != TeamAuthorizer(team) {
		t.Fatal("TeamFor must return the registered implementation")
	}

	registry.AfterTaskFor().AfterTask("task-1", `{"drama_production":"p1"}`)
	if len(afterTask.calls) != 1 || afterTask.calls[0].taskID != "task-1" || afterTask.calls[0].inputJSON != `{"drama_production":"p1"}` {
		t.Fatalf("AfterTask arguments must pass through unchanged, got %+v", afterTask.calls)
	}

	portraitInput := &struct{ Mode string }{Mode: "video"}
	if err := registry.PortraitFor().ValidatePortraitReferences("user-1", portraitInput); !errors.Is(err, portrait.err) {
		t.Fatalf("portrait error must reach the caller, got %v", err)
	}
	if len(portrait.calls) != 1 || portrait.calls[0].userID != "user-1" || portrait.calls[0].input != any(portraitInput) {
		t.Fatalf("portrait arguments must pass through unchanged, got %+v", portrait.calls)
	}

	workbenchInput := map[string]any{"mode": "text", "metadata": map[string]any{"source": "ecommerce-agent"}}
	prompt, err := registry.WorkbenchFor().PrepareWorkbenchTask("user-2", workbenchInput, "原始提示词")
	if prompt != "改写后的提示词" || !errors.Is(err, workbench.err) {
		t.Fatalf("workbench return values must reach the caller, got (%q, %v)", prompt, err)
	}
	if len(workbench.calls) != 1 || workbench.calls[0].userID != "user-2" || workbench.calls[0].prompt != "原始提示词" {
		t.Fatalf("workbench arguments must pass through unchanged, got %+v", workbench.calls)
	}
	if workbench.calls[0].input["mode"] != "text" {
		t.Fatalf("workbench input map must be the caller's map, got %+v", workbench.calls[0].input)
	}

	task := &model.Task{ID: "task-2", UserID: "team:team-1:user-2"}
	if err := registry.TeamFor().AuthorizeQueuedTask(task, "team-1"); !errors.Is(err, team.err) {
		t.Fatalf("team error must reach the caller, got %v", err)
	}
	if len(team.calls) != 1 || team.calls[0].task != task || team.calls[0].teamID != "team-1" {
		t.Fatalf("team arguments must pass through unchanged, got %+v", team.calls)
	}
}

// TestDomainHooksNoopReturnValuesMatchContract 逐个断言四个 Noop 的返回值契约。
func TestDomainHooksNoopReturnValuesMatchContract(t *testing.T) {
	// AfterTask 无返回值：调用后状态不变即为契约。
	noopAfterTask{}.AfterTask("task", "{}")

	if err := (noopPortrait{}).ValidatePortraitReferences("user", &struct{}{}); err != nil {
		t.Fatalf("noopPortrait must return nil error, got %v", err)
	}
	if err := (noopPortrait{}).ValidatePortraitReferences("user", nil); err != nil {
		t.Fatalf("noopPortrait must return nil error for nil input, got %v", err)
	}

	prompt, err := (noopWorkbench{}).PrepareWorkbenchTask("user", map[string]any{"mode": "text"}, "保持原样")
	if err != nil {
		t.Fatalf("noopWorkbench must return nil error, got %v", err)
	}
	if prompt != "保持原样" {
		t.Fatalf("noopWorkbench must not rewrite the prompt, got %q", prompt)
	}
	empty, err := (noopWorkbench{}).PrepareWorkbenchTask("user", nil, "")
	if err != nil || empty != "" {
		t.Fatalf("noopWorkbench must pass an empty prompt through unchanged, got (%q, %v)", empty, err)
	}

	if err := (noopTeam{}).AuthorizeQueuedTask(&model.Task{ID: "task"}, "team"); err != nil {
		t.Fatalf("noopTeam must return nil error, got %v", err)
	}
	if err := (noopTeam{}).AuthorizeQueuedTask(nil, ""); err != nil {
		t.Fatalf("noopTeam must return nil error for nil task, got %v", err)
	}
}
