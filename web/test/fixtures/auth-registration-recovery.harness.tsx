import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { AuthSessionPayload, AuthSettings, LocalUser } from "../../src/services/api/auth";

const dom = new Window({ url: "http://localhost/", settings: { disableJavaScriptFileLoading: true, disableCSSFileLoading: true } });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLAnchorElement: dom.HTMLAnchorElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    MutationObserver: dom.MutationObserver,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const antd = await import("antd");
const notifications: { kind: string; message: string }[] = [];
const message = Object.fromEntries(["success", "error", "warning"].map((kind) => [kind, (message: string) => notifications.push({ kind, message })]));
mock.module("antd", () => ({ ...antd, App: { ...antd.App, useApp: () => ({ message }) } }));
const applied: AuthSessionPayload[] = [];
mock.module("@/lib/user-session", () => ({ applyUserSession: async (payload: AuthSessionPayload) => applied.push(payload) }));
const { AuthLoginForm } = await import("../../src/components/auth/auth-login-form");
const { AuthRecoveryForm } = await import("../../src/components/auth/auth-recovery-form");
const { ProfilePhone } = await import("../../src/pages/settings/profile-phone");
const { ApiError, http } = await import("../../src/services/api/request");
const { invalidateAuthSessionCache } = await import("../../src/services/api/auth");
const { i18n } = await import("../../src/i18n");
const { useAuthSettingsStore } = await import("../../src/stores/use-auth-settings-store");

const user: LocalUser = { id: "registration-fixture", username: "new-user", displayName: "Test", role: "user", status: "active" };
const settings: AuthSettings = {
    firstUser: false,
    registrationEnabled: true,
    linuxdoEnabled: false,
    emailEnabled: false,
    emailCodeRequired: false,
    emailVerificationRequired: false,
    smsBindingAvailable: false,
    emailBindingAvailable: false,
    loginMode: "modal",
    captcha: { provider: "none" },
    smsLogin: false,
    emailLogin: false,
    smsRegistration: false,
    emailRegistration: false,
    smsAndEmailRegistration: false,
    agreementTitle: "测试服务协议",
};
let root: ReturnType<typeof createRoot> | undefined;
let get: ReturnType<typeof spyOn>;
let post: ReturnType<typeof spyOn>;
let registrations = 0;
let logins = 0;
let sessions = 0;
let authenticated = 0;
let loginExisting = false;
let registerResponse: () => Promise<{ user: LocalUser }>;
let sessionResponse: () => Promise<AuthSessionPayload>;
let challenges: Array<Record<string, unknown>> = [];

beforeEach(async () => {
    useAuthSettingsStore.setState({ settings: null, status: "idle", loadedAt: 0 });
    delete window.initGeetest4;
    registrations = logins = sessions = authenticated = 0;
    loginExisting = false;
    notifications.length = applied.length = 0;
    challenges = [];
    window.turnstile = {
        render: (_container, options) => {
            challenges.push(options);
            return challenges.length;
        },
        reset: () => {},
        remove: () => {},
    };
    invalidateAuthSessionCache();
    registerResponse = async () => ({ user });
    sessionResponse = async () => ({ user });
    post = spyOn(http, "post").mockImplementation(async (path) => {
        if (path === "/auth/login") {
            logins++;
            if (loginExisting) return { user };
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        if (path === "/auth/register") {
            registrations++;
            return registerResponse();
        }
        throw new Error(`Unexpected write: ${String(path)}`);
    });
    get = spyOn(http, "get").mockImplementation(async (path) => {
        if (path !== "/auth/session") throw new Error(`Unexpected read: ${String(path)}`);
        sessions++;
        return sessionResponse();
    });
    await i18n.changeLanguage("zh-CN");
});
afterEach(async () => {
    if (root) await act(async () => root!.unmount());
    root = undefined;
    document.body.innerHTML = "";
    get.mockRestore();
    post.mockRestore();
    invalidateAuthSessionCache();
});
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) value ? Object.defineProperty(globalThis, key, value) : Reflect.deleteProperty(globalThis, key);
});

async function input(label: string, value: string) {
    const node = document.querySelector<HTMLInputElement>(`input[aria-label="${label}"]`)!;
    expect(node).toBeTruthy();
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(node, value);
        node.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
}
async function submit() {
    await act(async () => document.querySelector("form")!.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true })));
}
async function acceptAgreement() {
    const checkbox = document.querySelector<HTMLInputElement>('input[type="checkbox"]');
    expect(checkbox).toBeTruthy();
    if (!checkbox!.checked) await act(async () => checkbox!.click());
}
async function showLogin(overrides: Partial<AuthSettings> = {}) {
    const host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    await act(async () => {
        root!.render(
            <antd.ConfigProvider theme={{ token: { motion: false } }}>
                <AuthLoginForm settings={{ ...settings, ...overrides }} settingsFailed={false} onReloadSettings={() => {}} next="/" onAuthenticated={() => authenticated++} onViewChange={() => {}} />
            </antd.ConfigProvider>,
        );
    });
    await input("用户名 / 邮箱", "new-user");
    await input("密码", "local-test-only-password");
    await acceptAgreement();
}
async function completeChallenge(token: string) {
    const callback = challenges.at(-1)?.callback as (token: string) => void;
    expect(callback).toBeFunction();
    await act(async () => callback(token));
}

function buttonByText(label: string) {
    const button = Array.from(document.querySelectorAll("button")).find((item) => item.textContent?.trim() === label);
    if (!button) throw new Error("Missing button: " + label);
    return button;
}

test("后台可在同一页查看三种登录入口并独立保存短信找回开关", async () => {
    const { default: SMSSettingsPanel } = await import("../../src/pages/admin/components/sms-settings-panel");
    const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
    const { MemoryRouter } = await import("react-router");
    let saved = { smsLogin: true, emailLogin: true, smsRegistration: false, emailRegistration: true, smsAndEmailRegistration: false, smsPasswordReset: false };
    get.mockImplementation(async (path) => {
        if (path === "/admin/sms/channels") return [{ id: "test", name: "测试渠道", provider: "aliyun", enabled: true, pluginEnabled: true, dailyLimit: 50, templates: [{ purpose: "login" }, { purpose: "password_reset" }] }];
        if (path === "/admin/settings/auth-policy") return saved;
        if (path === "/admin/sms/records") return { items: [], total: 0 };
        if (path === "/admin/plugins") return { plugins: [], states: {} };
        if (path === "/auth/settings") return { ...settings, ...saved, emailEnabled: true, wechatEnabled: true };
        throw Error("Unexpected request: " + path);
    });
    const put = spyOn(http, "put").mockImplementation(async (path, body) => {
        expect(path).toBe("/admin/settings/auth-policy");
        saved = { ...saved, ...(body as typeof saved) };
        return saved;
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    try {
        document.body.innerHTML = "<main></main>";
        root = createRoot(document.querySelector("main")!);
        await act(async () =>
            root!.render(
                <MemoryRouter>
                    <QueryClientProvider client={client}>
                        <SMSSettingsPanel />
                    </QueryClientProvider>
                </MemoryRouter>,
            ),
        );
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 20));
        });
        expect(document.body.textContent).toContain("配置微信登录");
        const label = Array.from(document.querySelectorAll("label")).find((el) => el.textContent?.includes("短信找回密码"));
        expect(label).toBeTruthy();
        await act(async () => label!.querySelector("input")!.click());
        await act(async () => buttonByText("保存认证策略").click());
        expect(saved).toMatchObject({ smsPasswordReset: true, smsLogin: true, emailLogin: true, smsRegistration: false });
    } finally {
        put.mockRestore();
        client.clear();
    }
});

test("短信、邮箱和微信可同时登录，新手机号同意协议并验证后直接注册登录", async () => {
    const writes: { path: string; body: unknown }[] = [];
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body });
        return path === "/auth/verification" ? { ticket: "signup-ticket", retryAfter: 60, expiresIn: 600 } : { user, registered: true };
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    await act(async () =>
        root!.render(
            <AuthLoginForm
                settings={{ ...settings, smsLogin: true, emailLogin: true, wechatEnabled: true, smsRegistration: true }}
                settingsFailed={false}
                onReloadSettings={() => {}}
                next="/"
                onAuthenticated={() => authenticated++}
                onViewChange={() => {}}
            />,
        ),
    );
    expect(document.querySelector('input[aria-label="手机号"]')).toBeTruthy();
    expect(document.querySelector('a[href*="/auth/wechat/start"]')).toBeNull();
    await acceptAgreement();
    expect(document.querySelector('a[href*="/auth/wechat/start"]')).toBeTruthy();
    const tabs = Array.from(document.querySelectorAll<HTMLButtonElement>('button[role="tab"]'));
    const emailTab = tabs.find((button) => button.textContent?.includes("邮箱"));
    expect(emailTab).toBeTruthy();
    await act(async () => emailTab!.click());
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    expect(document.querySelector('input[type="email"]')).toBeTruthy();
    await act(async () => buttonByText("手机号登录").click());
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    expect(document.querySelector('input[type="password"]')).toBeNull();
    expect(document.body.textContent).toContain("未注册的手机号验证通过后将自动注册并登录");
    expect(buttonByText("登录 / 注册")).toBeTruthy();
    await input("手机号", "13800138000");
    await act(async () => buttonByText("获取验证码").click());
    await input("短信验证码", "123456");
    await act(async () => document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
    await submit();
    expect(writes.map((w) => w.path)).toEqual(["/auth/verification", "/auth/verification/login"]);
    expect(writes[0].body).toMatchObject({ purpose: "login", method: "sms", autoRegister: true, phone: "13800138000" });
    expect(writes[1].body).toMatchObject({ ticket: "signup-ticket", smsCode: "123456", acceptedTerms: true });
    expect(authenticated).toBe(1);
});

test("邮箱关闭时，手机找回密码仍可发码并重置", async () => {
    const writes: { path: string; body: unknown }[] = [];
    let view = "";
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body });
        return { ticket: "recovery-ticket", retryAfter: 60, expiresIn: 600 };
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    await act(async () =>
        root!.render(
            <AuthRecoveryForm
                settings={{ ...settings, emailEnabled: false, smsPasswordReset: true }}
                onViewChange={(v) => {
                    view = v;
                }}
            />,
        ),
    );
    await input("手机号", "13800138000");
    await act(async () => buttonByText("获取验证码").click());
    await input("短信验证码", "123456");
    await input("新密码", "changed-password");
    await input("确认密码", "changed-password");
    await submit();
    expect(writes[0].body).toMatchObject({ purpose: "password_reset", method: "sms" });
    expect(writes[1]).toEqual({ path: "/auth/password-reset", body: { ticket: "recovery-ticket", phone: "13800138000", smsCode: "123456", password: "changed-password" } });
    expect(view).toBe("login");
});

test("个人中心换绑先使用当前密码申请绑定票据，再确认新手机号", async () => {
    const writes: { path: string; body: unknown }[] = [];
    get.mockImplementation(async () => ({ ...settings, smsBindingAvailable: true }));
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body });
        return path === "/auth/verification" ? { ticket: "bind-ticket", retryAfter: 60, expiresIn: 600 } : { user: { ...user, phone: "+8613900000000" } };
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    let saved: LocalUser | undefined;
    await act(async () =>
        root!.render(
            <ProfilePhone
                profile={{ user: { ...user, phone: "+8613800000000", phoneVerifiedAt: "2025-01-01" }, hasPassword: true, emailEnabled: false, linuxdoEnabled: false }}
                onSaved={(value) => {
                    saved = value;
                }}
            />,
        ),
    );
    await act(async () => buttonByText("更换手机号").click());
    await input("当前密码", "local-test-password");
    await input("手机号", "13900000000");
    await act(async () => buttonByText("获取验证码").click());
    await input("短信验证码", "123456");
    await submit();
    expect(writes[0].body).toMatchObject({ purpose: "bind", method: "sms", phone: "13900000000", password: "local-test-password" });
    expect(writes[1].path).toBe("/auth/verification/bind");
    expect(saved?.phone).toBe("+8613900000000");
});
async function beginRegistration(overrides: Partial<AuthSettings> = {}) {
    await showLogin(overrides);
    if (overrides.captcha?.provider === "turnstile") await completeChallenge("test-login-token");
    await submit();
    expect(document.body.textContent).toContain("该账号尚未注册");
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    await input("确认密码", "local-test-only-password");
    await acceptAgreement();
}

test("注册成功后多次会话失败只重试读取，最后正常进入", async () => {
    sessionResponse = async () => {
        if (sessions < 3) throw new Error("暂时离线");
        return { user };
    };
    await beginRegistration();
    await submit();
    expect(document.body.textContent).toContain("账号已创建");
    expect(document.activeElement).toBe(document.querySelector('[role="status"]'));
    expect(document.querySelector('input[aria-label="确认密码"]')).toBeNull();
    expect(authenticated).toBe(0);
    await submit();
    expect(authenticated).toBe(0);
    await submit();
    expect(registrations).toBe(1);
    expect(logins).toBe(1);
    expect(sessions).toBe(3);
    expect(applied).toEqual([{ user }]);
    expect(authenticated).toBe(1);
    expect(notifications.filter((notice) => notice.kind === "success")).toEqual([{ kind: "success", message: "注册成功" }]);
});

for (const scenario of ["guest", "401", "wrong-account", "disabled"] as const) {
    test(`恢复会话 ${scenario} 不会虚报登录成功或重复注册`, async () => {
        sessionResponse = async () => {
            if (scenario === "401") throw new ApiError("登录已失效", { status: 401 });
            return { user: scenario === "guest" ? null : scenario === "disabled" ? { ...user, status: "disabled" } : { ...user, id: "other-account" } };
        };
        await beginRegistration();
        await submit();
        await submit();
        expect(registrations).toBe(1);
        expect(sessions).toBe(2);
        expect(authenticated).toBe(0);
        expect(applied).toEqual([]);
        expect(notifications.some((notice) => notice.kind === "success")).toBe(false);
        expect(document.body.textContent).toContain("账号已创建");
    });
}

test("恢复失败可以回到密码登录，保留账号并清除注册步骤", async () => {
    sessionResponse = async () => {
        throw new Error("会话读取失败");
    };
    await beginRegistration();
    await submit();
    const back = [...document.querySelectorAll("button")].find((button) => button.textContent?.replace(/\s/g, "") === "去登录")!;
    await act(async () => back.click());
    expect(document.querySelector<HTMLInputElement>('input[aria-label="用户名 / 邮箱"]')!.value).toBe("new-user");
    expect(document.querySelector('input[aria-label="确认密码"]')).toBeNull();
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    loginExisting = true;
    sessionResponse = async () => ({ user });
    await submit();
    expect(logins).toBe(1);
    expect(notifications.some((notice) => notice.kind === "warning" && notice.message.includes("测试服务协议"))).toBe(true);
    await acceptAgreement();
    await submit();
    expect(logins).toBe(2);
    expect(registrations).toBe(1);
    expect(authenticated).toBe(1);
});

test("注册请求失败仍可修正后重试，首位管理员保留成功提示", async () => {
    registerResponse = async () => {
        if (registrations === 1) throw new Error("注册请求失败");
        return { user: { ...user, role: "admin" } };
    };
    sessionResponse = async () => ({ user: { ...user, role: "admin" } });
    await beginRegistration({ firstUser: true });
    await submit();
    expect(document.querySelector('input[aria-label="确认密码"]')).not.toBeNull();
    expect(sessions).toBe(0);
    await submit();
    expect(registrations).toBe(2);
    expect(authenticated).toBe(1);
    expect(notifications.filter((notice) => notice.kind === "success")).toEqual([{ kind: "success", message: "管理员账号已创建" }]);
});

test("同一轮快速提交和恢复中重复提交不会重复发请求", async () => {
    let resolveRegistration!: (value: { user: LocalUser }) => void;
    let resolveSession!: (value: AuthSessionPayload) => void;
    registerResponse = () => new Promise((resolve) => (resolveRegistration = resolve));
    sessionResponse = () => new Promise((resolve) => (resolveSession = resolve));
    await beginRegistration();
    await act(async () => {
        const form = document.querySelector("form")!;
        form.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true }));
        form.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true }));
    });
    expect(registrations).toBe(1);
    await act(async () => resolveRegistration({ user }));
    await submit();
    expect(sessions).toBe(1);
    expect(registrations).toBe(1);
    await act(async () => resolveSession({ user }));
    expect(authenticated).toBe(1);
});

test("Turnstile 登录转注册重新验证，注册失败可重试，已创建后仅恢复会话", async () => {
    const tokens: unknown[] = [];
    post.mockImplementation(async (path, body) => {
        tokens.push((body as { turnstileToken?: string }).turnstileToken);
        if (path === "/auth/login") {
            logins++;
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        expect(path).toBe("/auth/register");
        registrations++;
        if (registrations === 1) throw new Error("暂时离线");
        return { user };
    });
    sessionResponse = async () => {
        if (sessions === 1) throw new Error("会话暂时离线");
        return { user };
    };
    await beginRegistration({ captcha: { provider: "turnstile", siteKey: "test-site" } });
    await submit();
    expect(registrations).toBe(0);
    await completeChallenge("registration-token-1");
    await submit();
    expect(registrations).toBe(1);
    await submit();
    expect(registrations).toBe(1);
    await completeChallenge("registration-token-2");
    await submit();
    expect(document.body.textContent).toContain("账号已创建");
    expect(document.querySelector(".auth-turnstile")).toBeNull();
    await submit();
    expect(tokens).toEqual(["test-login-token", "registration-token-1", "registration-token-2"]);
    expect(registrations).toBe(2);
    expect(sessions).toBe(2);
    expect(authenticated).toBe(1);
});

function installGeetest() {
    const instances: Array<{ callbacks: Partial<Record<"ready" | "success" | "fail" | "error" | "close", () => void>>; shown: number }> = [];
    window.initGeetest4 = (_config, callback) => {
        const state = { callbacks: {} as Partial<Record<"ready" | "success" | "fail" | "error" | "close", () => void>>, shown: 0 };
        instances.push(state);
        const lot = `lot-${instances.length}`;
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
                return { lot_number: lot, captcha_output: "output", pass_token: "pass", gen_time: "1796500000" };
            },
            destroy() {},
        };
        callback(instance);
    };
    return instances;
}

test("极验登录转注册分别携带证明，创建后恢复会话不重新挑战", async () => {
    const instances = installGeetest();
    const bodies: Array<{ geetest?: { lot_number: string } }> = [];
    post.mockImplementation(async (path, body) => {
        bodies.push(body as { geetest?: { lot_number: string } });
        if (path === "/auth/login") {
            logins++;
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        expect(path).toBe("/auth/register");
        registrations++;
        return { user };
    });
    sessionResponse = async () => {
        if (sessions === 1) throw new Error("会话暂时离线");
        return { user };
    };
    await showLogin({ captcha: { provider: "geetest", captchaId: "captcha" } });
    await act(async () => instances[0].callbacks.ready!());
    await submit();
    await submit();
    expect(logins).toBe(0);
    expect(instances[0].shown).toBe(1);
    await act(async () => instances[0].callbacks.success!());
    expect(logins).toBe(1);
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    await input("确认密码", "local-test-only-password");
    await acceptAgreement();
    const registration = instances.at(-1)!;
    await act(async () => registration.callbacks.ready!());
    await submit();
    expect(registrations).toBe(0);
    await act(async () => registration.callbacks.success!());
    expect(registrations).toBe(1);
    expect(bodies[0].geetest?.lot_number).toBeTruthy();
    expect(bodies[1].geetest?.lot_number).not.toBe(bodies[0].geetest?.lot_number);
    expect(document.body.textContent).toContain("账号已创建");
    const count = instances.length;
    await submit();
    expect(instances).toHaveLength(count);
    expect(registrations).toBe(1);
    expect(authenticated).toBe(1);
});

test("验证码登录的发码与提交各自验证，取消发码不会启动倒计时", async () => {
    const instances = installGeetest();
    const writes: Array<{ path: string; body: unknown }> = [];
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body });
        if (path === "/auth/verification") return { ticket: "ticket", retryAfter: 60, expiresIn: 600 };
        if (path === "/auth/verification/login") return { user };
        throw new Error(`Unexpected write: ${String(path)}`);
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    await act(async () =>
        root!.render(
            <AuthLoginForm settings={{ ...settings, emailLogin: true, captcha: { provider: "geetest", captchaId: "captcha" } }} settingsFailed={false} onReloadSettings={() => {}} next="/" onAuthenticated={() => authenticated++} onViewChange={() => {}} />,
        ),
    );
    await input("邮箱", "login@example.com");
    await act(async () => instances[0].callbacks.ready!());
    const send = () => [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("获取验证码"))!;
    await act(async () => send().click());
    await act(async () => instances[0].callbacks.close!());
    expect(writes).toEqual([]);
    expect(send()).toBeTruthy();
    const codeChallenge = instances.at(-1)!;
    await act(async () => codeChallenge.callbacks.ready!());
    await act(async () => send().click());
    await act(async () => codeChallenge.callbacks.success!());
    expect(writes.map((value) => value.path)).toEqual(["/auth/verification"]);
    await input("邮件验证码", "123456");
    await submit();
    expect(writes).toHaveLength(1);
    expect(notifications.some((notice) => notice.kind === "warning" && notice.message.includes("测试服务协议"))).toBe(true);
    await acceptAgreement();
    const loginChallenge = instances.at(-1)!;
    await act(async () => loginChallenge.callbacks.ready!());
    await submit();
    expect(writes).toHaveLength(1);
    await act(async () => loginChallenge.callbacks.success!());
    expect(writes.map((value) => value.path)).toEqual(["/auth/verification", "/auth/verification/login"]);
    expect(writes[1].body).toMatchObject({ acceptedTerms: true, emailCode: "123456", ticket: "ticket" });
    expect(writes.every((value) => Boolean((value.body as { geetest?: unknown }).geetest))).toBe(true);
    expect(authenticated).toBe(1);
});

test("找回密码发码由极验保护，取消不发邮件，通过后才进入重置步骤", async () => {
    const instances = installGeetest();
    const bodies: unknown[] = [];
    post.mockImplementation(async (path, body) => {
        expect(path).toBe("/auth/password-reset-code");
        bodies.push(body);
        return { sent: true };
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    await act(async () => root!.render(<AuthRecoveryForm settings={{ ...settings, emailEnabled: true, captcha: { provider: "geetest", captchaId: "captcha" } }} onViewChange={() => {}} />));
    await input("账号邮箱", "recover@example.com");
    await act(async () => instances[0].callbacks.ready!());
    await submit();
    await act(async () => instances[0].callbacks.close!());
    expect(bodies).toEqual([]);
    const next = instances.at(-1)!;
    await act(async () => next.callbacks.ready!());
    await submit();
    await act(async () => next.callbacks.success!());
    expect(bodies).toMatchObject([{ email: "recover@example.com", geetest: { pass_token: "pass" } }]);
    expect(document.querySelector('input[autocomplete="one-time-code"]')).not.toBeNull();
});

test("切换登录方式后，旧发码响应不能覆盖当前验证码票据", async () => {
    let finishSend!: (value: { ticket: string; retryAfter: number; expiresIn: number }) => void;
    const writes: string[] = [];
    post.mockImplementation(async (path) => {
        writes.push(String(path));
        if (path === "/auth/verification")
            return new Promise((resolve) => {
                finishSend = resolve;
            });
        return { user };
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    const renderLogin = async (emailLogin: boolean) =>
        act(async () => root!.render(<AuthLoginForm settings={{ ...settings, emailLogin, smsLogin: !emailLogin }} settingsFailed={false} onReloadSettings={() => {}} next="/" onAuthenticated={() => authenticated++} onViewChange={() => {}} />));
    await renderLogin(true);
    await input("邮箱", "old@example.com");
    const send = [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("获取验证码"))!;
    await act(async () => send.click());
    await renderLogin(false);
    await act(async () => finishSend({ ticket: "stale-email-ticket", retryAfter: 60, expiresIn: 600 }));
    await input("手机号", "13800138000");
    await acceptAgreement();
    await submit();
    expect(writes).toEqual(["/auth/verification"]);
    expect(authenticated).toBe(0);
});

test("登录不显示邀请码也不发送 referralCode；注册支持预填、编辑、清空、无效提示且不阻断注册", async () => {
    const writes: Array<{ path: string; body: Record<string, unknown> }> = [];
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body: body as Record<string, unknown> });
        if (path === "/auth/login") {
            logins++;
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        if (path === "/auth/register") {
            registrations++;
            return { user };
        }
        throw new Error(`Unexpected write: ${String(path)}`);
    });
    window.sessionStorage.setItem("yingce:referral-code", "abcd2345");
    await showLogin();
    // 登录阶段不应显示邀请码输入框，也不应发送 referralCode
    expect(document.querySelector('input[aria-label="推广码（选填）"]')).toBeNull();
    await submit();
    expect(writes[0].path).toBe("/auth/login");
    expect(writes[0].body.referralCode).toBeUndefined();

    // 进入注册步骤后，应从 sessionStorage 预填并允许编辑
    const referralInput = document.querySelector<HTMLInputElement>('input[aria-label="推广码（选填）"]');
    expect(referralInput).toBeTruthy();
    expect(referralInput!.value).toBe("abcd2345");

    // 覆盖为无效格式时显示非阻断提示，仍可完成注册
    await input("推广码（选填）", "bad1");
    expect(referralInput!.value).toBe("BAD1");
    expect(document.body.textContent).toContain("推广码应为 8 位字母或数字");

    // 清空后 rerender 不恢复 sessionStorage 中的旧值，提交时不发送 referralCode
    await input("推广码（选填）", "");
    expect(referralInput!.value).toBe("");
    await act(async () => {
        root!.render(
            <antd.ConfigProvider theme={{ token: { motion: false } }}>
                <AuthLoginForm settings={settings} settingsFailed={false} onReloadSettings={() => {}} next="/" onAuthenticated={() => authenticated++} onViewChange={() => {}} />
            </antd.ConfigProvider>,
        );
    });
    expect(document.querySelector<HTMLInputElement>('input[aria-label="推广码（选填）"]')!.value).toBe("");
    await input("确认密码", "local-test-only-password");
    await acceptAgreement();
    await submit();
    expect(writes[1].path).toBe("/auth/register");
    expect(writes[1].body.referralCode).toBeUndefined();
    expect(authenticated).toBe(1);
});

test("注册手填有效小写推广码时自动转大写并随注册提交", async () => {
    const writes: Array<{ path: string; body: Record<string, unknown> }> = [];
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body: body as Record<string, unknown> });
        if (path === "/auth/login") {
            logins++;
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        if (path === "/auth/register") {
            registrations++;
            return { user };
        }
        throw new Error(`Unexpected write: ${String(path)}`);
    });
    window.sessionStorage.removeItem("yingce:referral-code");
    await beginRegistration();
    await input("推广码（选填）", "ab23cd45");
    expect(document.querySelector<HTMLInputElement>('input[aria-label="推广码（选填）"]')!.value).toBe("AB23CD45");
    await submit();
    expect(writes[1].path).toBe("/auth/register");
    expect(writes[1].body.referralCode).toBe("AB23CD45");
    expect(window.sessionStorage.getItem("yingce:referral-code")).toBeNull();
    expect(authenticated).toBe(1);
});

test("未勾选协议时三种 OAuth 入口无 href 且点击提示，勾选后才生成同意跳转链接", async () => {
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    await act(async () =>
        root!.render(
            <AuthLoginForm
                settings={{ ...settings, linuxdoEnabled: true, oidcEnabled: true, wechatEnabled: true }}
                settingsFailed={false}
                onReloadSettings={() => {}}
                next="/projects?tab=mine"
                onAuthenticated={() => authenticated++}
                onViewChange={() => {}}
            />,
        ),
    );
    const labels = ["使用 Linux.do 登录", "使用 OIDC 登录", "使用微信登录"];
    for (const label of labels) {
        const button = buttonByText(label);
        expect(button.getAttribute("href")).toBeNull();
        expect(button.tagName).toBe("BUTTON");
        await act(async () => button.click());
    }
    expect(notifications.filter((notice) => notice.kind === "warning" && notice.message.includes("测试服务协议"))).toHaveLength(3);
    expect(document.querySelector('a[href*="/auth/linuxdo/start"]')).toBeNull();
    expect(document.querySelector('a[href*="/auth/oidc/start"]')).toBeNull();
    expect(document.querySelector('a[href*="/auth/wechat/start"]')).toBeNull();
    await acceptAgreement();
    const linuxdo = document.querySelector<HTMLAnchorElement>('a[href*="/auth/linuxdo/start"]');
    const oidc = document.querySelector<HTMLAnchorElement>('a[href*="/auth/oidc/start"]');
    const wechat = document.querySelector<HTMLAnchorElement>('a[href*="/auth/wechat/start"]');
    expect(linuxdo?.getAttribute("href")).toContain("acceptedTerms=true");
    expect(oidc?.getAttribute("href")).toContain("acceptedTerms=true");
    expect(wechat?.getAttribute("href")).toContain("acceptedTerms=true");
});

test("未勾选协议提交密码登录无请求并提示，切换步骤与进入注册均重置为未勾选", async () => {
    const writes: Array<{ path: string; body: unknown }> = [];
    post.mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body });
        if (path === "/auth/login") {
            logins++;
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        if (path === "/auth/register") {
            registrations++;
            return { user };
        }
        throw new Error(`Unexpected write: ${String(path)}`);
    });
    document.body.innerHTML = "<main></main>";
    root = createRoot(document.querySelector("main")!);
    await act(async () =>
        root!.render(
            <antd.ConfigProvider theme={{ token: { motion: false } }}>
                <AuthLoginForm settings={{ ...settings, emailLogin: true, registrationEnabled: true }} settingsFailed={false} onReloadSettings={() => {}} next="/" onAuthenticated={() => authenticated++} onViewChange={() => {}} />
            </antd.ConfigProvider>,
        ),
    );
    const tabs = () => Array.from(document.querySelectorAll<HTMLButtonElement>('button[role="tab"]'));
    await act(async () =>
        tabs()
            .find((tab) => tab.textContent?.includes("密码"))!
            .click(),
    );
    await input("用户名 / 邮箱", "new-user");
    await input("密码", "local-test-only-password");
    await submit();
    expect(writes).toEqual([]);
    expect(notifications.some((notice) => notice.kind === "warning" && notice.message.includes("测试服务协议"))).toBe(true);
    await acceptAgreement();
    await act(async () =>
        tabs()
            .find((tab) => tab.textContent?.includes("邮箱"))!
            .click(),
    );
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    await acceptAgreement();
    await act(async () =>
        tabs()
            .find((tab) => tab.textContent?.includes("密码"))!
            .click(),
    );
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    await acceptAgreement();
    await submit();
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({ path: "/auth/login", body: { acceptedTerms: true, autoRegister: true } });
    expect(document.body.textContent).toContain("该账号尚未注册");
    expect(document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.checked).toBe(false);
    await input("确认密码", "local-test-only-password");
    await submit();
    expect(writes).toHaveLength(1);
    await acceptAgreement();
    await submit();
    expect(writes).toHaveLength(2);
    expect(writes[1]).toMatchObject({ path: "/auth/register", body: { acceptedTerms: true, username: "new-user" } });
    expect(authenticated).toBe(1);
});
