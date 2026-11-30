import { workspaceCommandLabel, type AgentPageContext, type WorkspacePageId } from "./agent-page-context";

export const AGENT_LIST_SEARCH_EVENT = "yingce:agent:list-search";

const MAX_OBSERVED_CONTROLS = 100;
const MAX_OBSERVED_LABEL_LENGTH = 200;

const commandButtons = new WeakMap<HTMLElement, string>();
const draftNumbers = new WeakMap<HTMLInputElement, { page: WorkspacePageId; min: number; max: number; apply: (value: number) => void }>();

export function agentCommandRef(command: string) {
    return (element: HTMLElement | null) => {
        if (element) {
            commandButtons.set(element, command);
            return () => {
                commandButtons.delete(element);
            };
        }
    };
}

export function registerAgentDraftNumber(element: HTMLInputElement, field: NonNullable<ReturnType<typeof draftNumbers.get>>) {
    draftNumbers.set(element, field);
    return () => {
        draftNumbers.delete(element);
    };
}

function controlMatches(element: HTMLElement, label: string) {
    const labels = element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement || element instanceof HTMLSelectElement ? Array.from(element.labels || [], (item) => item.textContent) : [];
    const names = [element.getAttribute("aria-label"), element.title, element.getAttribute("placeholder"), ...labels];
    if (element.matches("button,a,[role=tab],[role=button]")) names.push(element.textContent);
    return names.some((value) => value?.trim().replace(/\s+/gu, " ") === label);
}

function controlLabel(element: HTMLElement) {
    const labels = element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement || element instanceof HTMLSelectElement ? Array.from(element.labels || [], (item) => item.textContent) : [];
    const values = [element.getAttribute("aria-label"), ...labels, element.getAttribute("title"), element.getAttribute("placeholder")];
    if (element.matches("button,a,[role=tab],[role=button]")) values.push(element.textContent);
    return (
        values
            .find((value) => value?.trim())
            ?.trim()
            .replace(/\s+/gu, " ") || "未标注控件"
    );
}

function inspectControl(element: HTMLElement) {
    const command = commandButtons.get(element);
    if (command) return { label: controlLabel(element), type: "button", executable: true };
    if (element instanceof HTMLInputElement) {
        if (element.type === "password") return { label: controlLabel(element), type: "password", executable: false };
        if (element.type === "number" || element.getAttribute("role") === "spinbutton") return { label: controlLabel(element), type: "number", executable: false };
        return { label: controlLabel(element), type: "text", executable: false };
    }
    if (element instanceof HTMLTextAreaElement) return { label: controlLabel(element), type: "text", executable: false };
    if (element instanceof HTMLSelectElement || element.getAttribute("role") === "combobox") return { label: controlLabel(element), type: "select", executable: false };
    if (element.getAttribute("role") === "switch" || element.getAttribute("role") === "checkbox" || element.getAttribute("role") === "radio") return { label: controlLabel(element), type: "toggle", executable: false };
    return { label: controlLabel(element), type: "button", executable: false };
}

export type AgentPageControl = { label: string; type: string; executable: boolean };

function inspectedControlsMessage(items: AgentPageControl[]) {
    if (!items.length) return "当前页面没有可识别的操作位置";
    const directCount = items.filter((item) => item.executable).length;
    const userCount = items.length - directCount;
    const parts = [`我看到了 ${items.length} 个可以操作的位置`];
    if (directCount) parts.push(`${directCount} 个可以直接帮你操作`);
    if (userCount) parts.push(`${userCount} 个需要你亲自填写或确认`);
    return `${parts.join("，")}。`;
}

function visiblePageControls(root: Document, selector: string, matches: (element: HTMLElement) => boolean) {
    const visible = (element: HTMLElement) => element.getClientRects().length > 0 && getComputedStyle(element).visibility === "visible" && (!element.checkVisibility || element.checkVisibility({ opacityProperty: true, visibilityProperty: true }));
    const dialogs = Array.from(root.querySelectorAll<HTMLElement>("[role=dialog][aria-modal=true],[role=alertdialog],.ant-drawer-open .ant-drawer-content")).filter(visible);
    const scope = dialogs.at(-1) || root;
    return Array.from(scope.querySelectorAll<HTMLElement>(selector)).filter((element) => {
        if (element.closest(".canvas-agent-panel,.canvas-agent-launcher,[data-agent-entry],[data-agent-tool-card],[inert],[hidden],[aria-hidden=true],[aria-disabled=true],[contenteditable=true]") || element.matches(":disabled")) return false;
        return visible(element) && matches(element);
    });
}

function highlightPageControl(control: HTMLElement) {
    control.scrollIntoView({ block: "nearest", inline: "nearest" });
    control.setAttribute("data-agent-located", "");
    window.setTimeout(() => control.removeAttribute("data-agent-located"), 4500);
}

export type PreparedAgentFormAction = { callId: string; execute: () => string };

export type AgentPageControlApplyResult = {
    message: string;
    observation?: {
        action: "inspect" | "locate" | "search" | "invoke";
        message: string;
        controls?: Array<{ label: string; type: string; executable: boolean }>;
    };
};

export function prepareBrowserFormApproval(detail: Record<string, unknown>, context?: AgentPageContext, root: Document = document): PreparedAgentFormAction | undefined {
    const call = detail.call as { id?: string; function?: { name?: string; arguments?: string } } | undefined;
    if ((detail.toolName || call?.function?.name) !== "workspace_form_action") return;
    const callId = detail.callId || call?.id;
    const raw = detail.arguments ?? call?.function?.arguments;
    const args = (typeof raw === "string" ? JSON.parse(raw) : raw) as { action?: string; label?: string; number?: number } | undefined;
    if (typeof callId !== "string" || typeof args?.label !== "string" || !args.label.trim() || (args.action !== "press" && args.action !== "setNumber")) throw new Error("页面操作参数无效，请重新发起");
    const label = args.label.trim();
    const numeric = args.action === "setNumber";
    if (numeric && !Number.isFinite(args.number)) throw new Error("请提供有效数值");
    const selector = numeric ? "input[type=number],input[role=spinbutton],input:not([type]),input[type=text]" : "button,[role=tab],[role=switch],[role=checkbox],[role=radio]";
    const resolveTarget = () => visiblePageControls(root, selector, (item) => controlMatches(item, label));
    const matches = resolveTarget();
    if (matches.length !== 1) throw new Error(matches.length ? `当前页面有多个「${label}」，请先选择具体目标` : `当前页面没有可用的「${label}」`);
    const target = matches[0];
    const row = target.closest("[data-row-key]");
    const rowKey = row?.getAttribute("data-row-key");
    const input = target instanceof HTMLInputElement && draftNumbers.has(target) ? target : undefined;
    const originalValue = input?.value;
    const command = commandButtons.get(target);
    let consumed = false;
    return {
        callId,
        execute: () => {
            if (consumed) return "本次操作已处理";
            consumed = true;
            const live = resolveTarget();
            if (live.length !== 1 || live[0] !== target || target.closest("[data-row-key]") !== row || row?.getAttribute("data-row-key") !== rowKey || (input && (input.readOnly || input.value !== originalValue))) return "目标控件已变化，已跳过操作";
            highlightPageControl(target);
            if (input && numeric) {
                const field = draftNumbers.get(input);
                const number = args.number!;
                if (field && context?.kind === "workspace" && field.page === context.pageId) {
                    if (!Number.isSafeInteger(number) || number < field.min || number > field.max) return "数值超出页面允许范围，已跳过填写";
                    field.apply(number);
                    return `已将「${label}」的草稿设为 ${number}，请核对后保存`;
                }
            }
            if (!numeric && command && commandButtons.get(target) === command && context?.kind === "workspace" && workspaceCommandLabel(context.pageId, command)) {
                target.click();
                return `已操作「${label}」`;
            }
            return numeric ? `已定位「${label}」，请在原表单核对并填写 ${args.number}` : `已定位「${label}」，请在页面上亲自确认`;
        },
    };
}

export function applyAgentPageControl(value: unknown, context?: AgentPageContext, root: Document = document): AgentPageControlApplyResult {
    const command = value as { action?: unknown; label?: unknown; query?: unknown } | null;
    if (!command || typeof command.label !== "string" || (command.action !== "inspect" && command.action !== "locate" && command.action !== "search" && command.action !== "invoke")) return { message: "页面动作无效" };
    const inspect = command.action === "inspect";
    const invoke = command.action === "invoke";
    const commandTitle = invoke && context?.kind === "workspace" ? workspaceCommandLabel(context.pageId, command.label) : undefined;
    if (invoke && !commandTitle) return { message: "此页面未登记该操作", observation: { action: "invoke", message: "此页面未登记该操作" } };
    const search = command.action === "search";
    if (inspect && (command.label || command.query !== undefined)) return { message: "页面控件检查参数无效" };
    if (!inspect && (search ? typeof command.query !== "string" : !command.label)) return { message: "页面动作缺少参数", observation: { action: command.action as "locate" | "search" | "invoke", message: "页面动作缺少参数" } };
    const label = command.label;
    const selector = inspect
        ? "button,a[href],input:not([type=hidden]),select,textarea,[role=tab],[role=button],[role=combobox],[role=switch],[role=checkbox],[role=radio]"
        : invoke
          ? "button"
          : search
            ? "input[data-agent-list-search]"
            : "button,a[href],input:not([type=hidden]),select,textarea,[role=tab],[role=button],[role=combobox],[role=switch]";
    const controls = visiblePageControls(root, selector, (element) => (inspect ? true : invoke ? commandButtons.get(element) === label : !label || controlMatches(element, label)));
    if (inspect) {
        const distinct = new Map<string, AgentPageControl>();
        for (const element of controls) {
            const item = inspectControl(element);
            distinct.set(`${item.label}\u0000${item.type}\u0000${item.executable}`, item);
        }
        const eligible = Array.from(distinct.values()).filter((item) => item.label.length <= MAX_OBSERVED_LABEL_LENGTH || Array.from(item.label).length <= MAX_OBSERVED_LABEL_LENGTH);
        const items = eligible.length > MAX_OBSERVED_CONTROLS ? eligible.sort((first, second) => Number(second.executable) - Number(first.executable)).slice(0, MAX_OBSERVED_CONTROLS) : eligible;
        const omitted = distinct.size - items.length;
        const message = omitted ? `页面上有 ${distinct.size} 个操作位置，本次列出 ${items.length} 个。` : inspectedControlsMessage(items);
        return { message, observation: { action: "inspect", message, controls: items } };
    }
    if (!controls.length) {
        const message = search ? "当前页面没有匹配的搜索框" : `当前页面找不到可用的「${commandTitle || label}」`;
        return { message, observation: { action: command.action as "locate" | "search" | "invoke", message } };
    }
    if (controls.length !== 1) {
        const message = "有多个相同位置，请在页面上选择目标";
        return { message, observation: { action: command.action as "locate" | "search" | "invoke", message } };
    }
    const control = controls[0];
    if (invoke) {
        control.click();
        const message = `已执行「${commandTitle}」`;
        return { message, observation: { action: "invoke", message } };
    }
    if (search) {
        const applied = !control.dispatchEvent(new CustomEvent(AGENT_LIST_SEARCH_EVENT, { detail: command.query, cancelable: true }));
        const message = applied ? `已${command.query ? `按「${command.query}」筛选` : "清除搜索"}` : "搜索框当前无法应用筛选";
        return { message, observation: { action: "search", message } };
    }
    highlightPageControl(control);
    const message = `已定位「${label}」，可在原处继续操作`;
    return { message, observation: { action: "locate", message } };
}
