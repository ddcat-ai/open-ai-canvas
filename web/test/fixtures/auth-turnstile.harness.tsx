import { afterAll, afterEach, beforeEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { CaptchaProof, GeetestProof, PublicCaptchaSetting } from "../../src/services/api/captcha";

const dom = new Window({ url: "http://localhost/", settings: { disableJavaScriptFileLoading: true, disableCSSFileLoading: true } });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { TurnstileWidget } = await import("../../src/components/auth/turnstile-widget");
const { useAuthCaptcha, CaptchaCancelledError } = await import("../../src/components/auth/use-auth-captcha");
let root: ReturnType<typeof createRoot>;
let tokens: string[];
let renders: Array<Record<string, unknown>>;
let removed: Array<string | number>;
let width: number;
let observers: Array<{ active: boolean; callback: () => void }>;
let append: ReturnType<typeof spyOn>;
const nativeWidth = Object.getOwnPropertyDescriptor(dom.HTMLElement.prototype, "clientWidth");
Object.defineProperty(dom.HTMLElement.prototype, "clientWidth", { configurable: true, get: () => width });

beforeEach(() => {
    tokens = [];
    renders = [];
    removed = [];
    width = 320;
    observers = [];
    Object.defineProperty(window, "ResizeObserver", {
        configurable: true,
        value: class {
            active = false;
            constructor(public callback: () => void) {
                observers.push(this);
            }
            observe() {
                this.active = true;
            }
            disconnect() {
                this.active = false;
            }
        },
    });
    delete window.turnstile;
    delete window.initGeetest4;
    document.head.innerHTML = "";
    document.body.innerHTML = "<main></main>";
    const originalAppend = document.head.appendChild.bind(document.head);
    append = spyOn(document.head, "appendChild").mockImplementation((node) => {
        // Keep the actual element and lifecycle events, without loading external JavaScript.
        if (node instanceof dom.HTMLScriptElement) node.type = "application/x-turnstile-test";
        return originalAppend(node);
    });
    root = createRoot(document.querySelector("main")!);
});
afterEach(async () => {
    await act(async () => root.unmount());
    append.mockRestore();
});
afterAll(() => {
    if (nativeWidth) Object.defineProperty(dom.HTMLElement.prototype, "clientWidth", nativeWidth);
    else Reflect.deleteProperty(dom.HTMLElement.prototype, "clientWidth");
    dom.happyDOM.abort();
});

function api() {
    window.turnstile = {
        render: (_node, options) => {
            renders.push(options);
            return renders.length;
        },
        reset: () => {},
        remove: (id) => removed.push(id),
    };
}
async function mount(siteKey = "test-site", resetKey = 0) {
    await act(async () => root.render(<TurnstileWidget siteKey={siteKey} resetKey={resetKey} onToken={(token) => tokens.push(token)} />));
}
async function callback(name: string, token?: string) {
    await act(async () => (renders.at(-1)![name] as (token?: string) => void)(token));
}
async function retry() {
    const button = [...document.querySelectorAll("button")].find((node) => node.textContent === "重新加载验证")!;
    expect(button).toBeTruthy();
    expect(button.type).toBe("button");
    await act(async () => button.click());
}
async function resize(nextWidth: number) {
    width = nextWidth;
    await act(async () => {
        for (const observer of [...observers]) if (observer.active) observer.callback();
    });
}

test("关闭或缺失站点密钥不加载第三方脚本", async () => {
    await mount("");
    expect(document.querySelector("script")).toBeNull();
    expect(document.querySelector(".auth-turnstile")).toBeNull();
});

test("失败脚本移除，重新加载后可以取得令牌", async () => {
    await mount();
    const first = document.getElementById("cloudflare-turnstile-api")!;
    await act(async () => first.dispatchEvent(new dom.Event("error")));
    expect(document.querySelector('[role="status"]')!.textContent).toContain("加载失败");
    expect(document.querySelector("script")).toBeNull();
    await retry();
    const second = document.getElementById("cloudflare-turnstile-api")!;
    expect(second).not.toBe(first);
    api();
    await act(async () => second.dispatchEvent(new dom.Event("load")));
    await callback("callback", "token-after-retry");
    expect(tokens.at(-1)).toBe("token-after-retry");
    expect(document.querySelector('[role="status"]')).toBeNull();
});

test("脚本无事件时有限超时，显示重试入口", async () => {
    let timeout: (() => void) | undefined;
    const original = window.setTimeout.bind(window);
    const timer = spyOn(window, "setTimeout").mockImplementation(((handler: () => void, delay: number) => {
        if (delay === 10000) {
            timeout = handler;
            return 123;
        }
        return original(handler, delay);
    }) as typeof window.setTimeout);
    try {
        await mount();
        expect(timeout).toBeFunction();
        await act(async () => timeout!());
        expect(document.querySelector('[role="status"]')!.textContent).toContain("加载超时");
        expect(document.querySelector("script")).toBeNull();
        api();
        await retry();
        await callback("callback", "recovered");
        expect(tokens.at(-1)).toBe("recovered");
    } finally {
        timer.mockRestore();
    }
});

for (const event of ["expired-callback", "error-callback", "timeout-callback"]) {
    test(`${event} 清除旧令牌，重试保留新的实例回调`, async () => {
        api();
        await mount();
        const stale = renders[0].callback as (token: string) => void;
        await callback("callback", "old");
        await callback(event);
        expect(tokens.at(-1)).toBe("");
        expect(document.querySelector('[role="status"]')).not.toBeNull();
        await retry();
        await callback("callback", "new");
        await act(async () => stale("late"));
        expect(tokens.at(-1)).toBe("new");
        expect(removed).toEqual([1]);
    });
}

test("窄容器使用 compact，较宽容器使用 flexible", async () => {
    api();
    width = 272;
    await mount();
    expect(renders[0].size).toBe("compact");
    width = 360;
    await mount("test-site", 1);
    expect(renders[1].size).toBe("flexible");
});

test("跨过 300px 阈值时双向重建并清除令牌，旧实例不能回填", async () => {
    api();
    await mount();
    const first = renders[0];
    await callback("callback", "wide-token");
    await resize(299);
    expect(renders.map((options) => options.size)).toEqual(["flexible", "compact"]);
    expect(tokens.at(-1)).toBe("");
    await act(async () => (first.callback as (token: string) => void)("late-wide-token"));
    expect(tokens.at(-1)).toBe("");
    await callback("callback", "compact-token");
    const second = renders[1];
    await resize(300);
    expect(renders.map((options) => options.size)).toEqual(["flexible", "compact", "flexible"]);
    expect(tokens.at(-1)).toBe("");
    await callback("callback", "new-wide-token");
    await act(async () => {
        (second.callback as (token: string) => void)("late-compact-token");
        (second["error-callback"] as () => void)();
    });
    expect(tokens.at(-1)).toBe("new-wide-token");
    expect(document.querySelector('[role="status"]')).toBeNull();
    expect(removed).toEqual([1, 2]);
});

test("同一尺寸档和暂时隐藏不重建，也不清除已通过的令牌", async () => {
    api();
    await mount();
    await callback("callback", "wide-token");
    for (const next of [480, 300, 0, 320]) await resize(next);
    expect(renders).toHaveLength(1);
    expect(removed).toEqual([]);
    expect(tokens.at(-1)).toBe("wide-token");
    await resize(272);
    await callback("callback", "compact-token");
    for (const next of [150, 299, 0, 272]) await resize(next);
    expect(renders).toHaveLength(2);
    expect(tokens.at(-1)).toBe("compact-token");
});

test("脚本加载期间改变尺寸只渲染当前档位，继续复用同一脚本", async () => {
    await mount();
    const script = document.getElementById("cloudflare-turnstile-api")!;
    await resize(272);
    expect(document.querySelectorAll("script")).toHaveLength(1);
    expect(document.getElementById("cloudflare-turnstile-api")).toBe(script);
    api();
    await act(async () => script.dispatchEvent(new dom.Event("load")));
    expect(renders.map((options) => options.size)).toEqual(["compact"]);
});

test("卸载后断开尺寸监听并忽略排队中的尺寸和验证回调", async () => {
    api();
    await mount();
    await callback("callback", "accepted-token");
    const staleObserver = observers[0];
    const staleToken = renders[0].callback as (token: string) => void;
    await act(async () => root.render(null));
    expect(observers.every((observer) => !observer.active)).toBe(true);
    await act(async () => {
        width = 272;
        staleObserver.callback();
        staleToken("late-token");
    });
    expect(tokens.at(-1)).toBe("accepted-token");
    expect(renders).toHaveLength(1);
    expect(removed).toEqual([1]);
});

type ChallengeEvent = "ready" | "success" | "fail" | "error" | "close";
const proof: GeetestProof = { lot_number: "lot", captcha_output: "output", pass_token: "pass", gen_time: "1796500000" };
function geetestAPI() {
    const instances: Array<{ callbacks: Partial<Record<ChallengeEvent, () => void>>; shown: number; destroyed: boolean; result: GeetestProof | false }> = [];
    const options: Record<string, unknown>[] = [];
    window.initGeetest4 = (config, callback) => {
        options.push(config);
        const state = { callbacks: {} as Partial<Record<ChallengeEvent, () => void>>, shown: 0, destroyed: false, result: proof as GeetestProof | false };
        instances.push(state);
        const instance = {
            onReady(fn: () => void) {
                state.callbacks.ready = fn;
                return instance;
            },
            onSuccess(fn: () => void) {
                state.callbacks.success = fn;
                return instance;
            },
            onFail(fn: () => void) {
                state.callbacks.fail = fn;
                return instance;
            },
            onError(fn: () => void) {
                state.callbacks.error = fn;
                return instance;
            },
            onClose(fn: () => void) {
                state.callbacks.close = fn;
                return instance;
            },
            showCaptcha() {
                state.shown++;
            },
            getValidate() {
                return state.result;
            },
            destroy() {
                state.destroyed = true;
            },
        };
        callback(instance);
    };
    return { instances, options };
}
function CaptchaForm({ setting, scope = "login", action, errors }: { setting: PublicCaptchaSetting; scope?: string; action: (proof: CaptchaProof) => Promise<void>; errors: Error[] }) {
    const captcha = useAuthCaptcha(setting, scope);
    return (
        <form
            onSubmit={(event) => {
                event.preventDefault();
                void captcha.run(action).catch((cause: Error) => errors.push(cause));
            }}
        >
            {captcha.widget}
            <button type="submit" disabled={captcha.blocked || captcha.busy}>
                提交
            </button>
        </form>
    );
}
async function mountController(setting: PublicCaptchaSetting, action: (proof: CaptchaProof) => Promise<void>, errors: Error[], scope = "login") {
    await act(async () => root.render(<CaptchaForm setting={setting} action={action} errors={errors} scope={scope} />));
}
async function submitController() {
    await act(async () => document.querySelector("form")!.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true })));
}

test("极验提前初始化，业务等待 ready 和验证成功，重复提交不会重放", async () => {
    const sdk = geetestAPI();
    const bodies: CaptchaProof[] = [];
    const errors: Error[] = [];
    await mountController(
        { provider: "geetest", captchaId: "captcha" },
        async (value) => {
            bodies.push(value);
        },
        errors,
    );
    expect(sdk.options[0]).toMatchObject({ captchaId: "captcha", product: "bind", protocol: "https://" });
    expect(sdk.instances[0].shown).toBe(0);
    expect(document.querySelector("button[type=submit]")!.hasAttribute("disabled")).toBe(true);
    await act(async () => sdk.instances[0].callbacks.ready!());
    await submitController();
    await submitController();
    expect(sdk.instances[0].shown).toBe(1);
    expect(bodies).toEqual([]);
    await act(async () => sdk.instances[0].callbacks.success!());
    expect(bodies).toEqual([{ geetest: proof }]);
    expect(sdk.instances[0].destroyed).toBe(true);
    await act(async () => sdk.instances[0].callbacks.success!());
    expect(bodies).toHaveLength(1);
    expect(errors.every((error) => error instanceof CaptchaCancelledError)).toBe(true);
});

for (const event of ["close", "fail", "error"] as const) {
    test(`极验 ${event} 不发送请求，下一次挑战可恢复`, async () => {
        const sdk = geetestAPI();
        const bodies: CaptchaProof[] = [];
        const errors: Error[] = [];
        await mountController(
            { provider: "geetest", captchaId: "captcha" },
            async (value) => {
                bodies.push(value);
            },
            errors,
        );
        await act(async () => sdk.instances[0].callbacks.ready!());
        await submitController();
        await act(async () => sdk.instances[0].callbacks[event]!());
        expect(bodies).toEqual([]);
        expect(errors).toHaveLength(1);
        expect(errors[0] instanceof CaptchaCancelledError).toBe(event === "close");
        expect(sdk.instances[0].destroyed).toBe(true);
        await act(async () => sdk.instances[1].callbacks.ready!());
        await submitController();
        await act(async () => sdk.instances[1].callbacks.success!());
        expect(bodies).toEqual([{ geetest: proof }]);
    });
}

test("极验无效凭据、配置切换、卸载后的旧回调都不能提交业务", async () => {
    const sdk = geetestAPI();
    const bodies: CaptchaProof[] = [];
    const errors: Error[] = [];
    const action = async (value: CaptchaProof) => {
        bodies.push(value);
    };
    await mountController({ provider: "geetest", captchaId: "captcha" }, action, errors);
    await act(async () => sdk.instances[0].callbacks.ready!());
    await submitController();
    sdk.instances[0].result = { ...proof, pass_token: "" };
    await act(async () => sdk.instances[0].callbacks.success!());
    expect(bodies).toEqual([]);
    await act(async () => sdk.instances[1].callbacks.ready!());
    await submitController();
    await mountController({ provider: "geetest", captchaId: "changed" }, action, errors, "register");
    await act(async () => sdk.instances[1].callbacks.success!());
    expect(bodies).toEqual([]);
    const last = sdk.instances.at(-1)!;
    await act(async () => last.callbacks.ready!());
    await submitController();
    await act(async () => root.render(null));
    await act(async () => last.callbacks.success!());
    expect(bodies).toEqual([]);
    expect(last.destroyed).toBe(true);
});

test("极验脚本加载失败可重试，加载期间只插入一个脚本", async () => {
    const bodies: CaptchaProof[] = [];
    const errors: Error[] = [];
    const action = async (value: CaptchaProof) => {
        bodies.push(value);
    };
    await mountController({ provider: "geetest", captchaId: "captcha" }, action, errors);
    const script = document.getElementById("geetest-v4-api")!;
    expect(script).toBeTruthy();
    await mountController({ provider: "geetest", captchaId: "changed" }, action, errors);
    expect(document.querySelectorAll("script")).toHaveLength(1);
    await act(async () => script.dispatchEvent(new dom.Event("error")));
    expect(document.querySelector("script")).toBeNull();
    expect(document.querySelector('[role="status"]')!.textContent).toContain("加载失败");
    const sdk = geetestAPI();
    await retry();
    await act(async () => sdk.instances[0].callbacks.ready!());
    await submitController();
    await act(async () => sdk.instances[0].callbacks.success!());
    expect(bodies).toEqual([{ geetest: proof }]);
});

test("Turnstile 每次业务提交都消费令牌，失败重试需要新令牌", async () => {
    api();
    const bodies: CaptchaProof[] = [];
    const errors: Error[] = [];
    await mountController(
        { provider: "turnstile", siteKey: "site" },
        async (value) => {
            bodies.push(value);
            throw new Error("请求失败");
        },
        errors,
    );
    await callback("callback", "first");
    await submitController();
    await submitController();
    expect(bodies).toEqual([{ turnstileToken: "first" }]);
    await callback("callback", "second");
    await submitController();
    expect(bodies).toEqual([{ turnstileToken: "first" }, { turnstileToken: "second" }]);
});

test("取消极验后等待按钮重新可用再恢复焦点，卸载不会抢焦点", async () => {
    const sdk = geetestAPI();
    const errors: Error[] = [];
    await mountController({ provider: "geetest", captchaId: "captcha" }, async () => {}, errors);
    await act(async () => sdk.instances[0].callbacks.ready!());
    const trigger = document.querySelector<HTMLButtonElement>("button[type=submit]")!;
    trigger.focus();
    await act(async () => trigger.click());
    expect(trigger.disabled).toBe(true);
    trigger.blur();
    await act(async () => sdk.instances[0].callbacks.close!());
    expect(trigger.disabled).toBe(true);
    await act(async () => sdk.instances[1].callbacks.ready!());
    await act(async () => new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve())));
    expect(trigger.disabled).toBe(false);
    expect(document.activeElement).toBe(trigger);
    await act(async () => trigger.click());
    await act(async () => root.render(null));
    const destination = document.createElement("button");
    document.body.append(destination);
    destination.focus();
    await act(async () => new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve())));
    expect(document.activeElement).toBe(destination);
});
