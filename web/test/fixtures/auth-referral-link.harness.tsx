import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { AuthSessionPayload, AuthSettings, LocalUser } from "../../src/services/api/auth";

const dom = new Window({ url: "http://localhost/", settings: { disableJavaScriptFileLoading: true, disableCSSFileLoading: true } });
// happy-dom 取消 motion/react 动画时会 reject Animation.finished，在测试宿主中吞掉动画生命周期以避免未捕获 AbortError。
dom.HTMLElement.prototype.animate = (() => ({
    cancel() {},
    finish() {},
    play() {},
    pause() {},
    finished: Promise.resolve(),
})) as unknown as typeof Element.prototype.animate;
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
const { MemoryRouter, Route, Routes, useLocation } = await import("react-router");
const { MotionConfig } = await import("motion/react");
const antd = await import("antd");
const notifications: { kind: string; message: string }[] = [];
const message = Object.fromEntries(["success", "error", "warning"].map((kind) => [kind, (text: string) => notifications.push({ kind, message: text })]));
mock.module("antd", () => ({ ...antd, App: { ...antd.App, useApp: () => ({ message }) } }));
mock.module("@/lib/user-session", () => ({ applyUserSession: async () => {} }));

const { AuthScene } = await import("../../src/pages/auth/auth-scene");
const { AuthRoutePanel } = await import("../../src/pages/auth/auth-route-panel");
const { AuthDialogHost } = await import("../../src/components/auth/auth-dialog-host");
const { referralLink } = await import("../../src/services/api/referral");
const { ApiError, http } = await import("../../src/services/api/request");
const { invalidateAuthSessionCache } = await import("../../src/services/api/auth");
const { i18n } = await import("../../src/i18n");
const { useAuthSettingsStore } = await import("../../src/stores/use-auth-settings-store");
const { useAuthDialogStore } = await import("../../src/stores/use-auth-dialog-store");
const { useUserStore } = await import("../../src/stores/use-user-store");

const user: LocalUser = {
    id: "ref-link-user",
    username: "new-user",
    displayName: "Test",
    role: "user",
    status: "active",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
};

const baseSettings: AuthSettings = {
    firstUser: false,
    registrationEnabled: true,
    linuxdoEnabled: false,
    emailEnabled: false,
    emailCodeRequired: false,
    emailVerificationRequired: false,
    smsBindingAvailable: false,
    emailBindingAvailable: false,
    loginMode: "page",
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
let writes: Array<{ path: string; body: Record<string, unknown> }> = [];

function LocationProbe() {
    const location = useLocation();
    return <output data-location>{location.pathname + location.search}</output>;
}

beforeEach(async () => {
    writes = [];
    notifications.length = 0;
    window.sessionStorage.clear();
    useAuthSettingsStore.setState({ settings: null, status: "idle", loadedAt: 0 });
    useAuthDialogStore.setState({ open: false, view: "login", next: null });
    useUserStore.setState({ user: null, hydrated: true } as Partial<ReturnType<typeof useUserStore.getState>>);
    invalidateAuthSessionCache();
    post = spyOn(http, "post").mockImplementation(async (path, body) => {
        writes.push({ path: String(path), body: (body || {}) as Record<string, unknown> });
        if (path === "/auth/login") {
            throw new ApiError("尚未注册", { status: 404, reason: "account_not_registered", details: { accountKind: "username" } });
        }
        if (path === "/auth/register") {
            return { user };
        }
        throw new Error(`Unexpected write: ${String(path)}`);
    });
    get = spyOn(http, "get").mockImplementation(async (path) => {
        if (path === "/auth/session") return { user } satisfies AuthSessionPayload;
        if (path === "/auth/settings") return useAuthSettingsStore.getState().settings ?? baseSettings;
        throw new Error(`Unexpected read: ${String(path)}`);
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
    window.sessionStorage.clear();
});

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) value ? Object.defineProperty(globalThis, key, value) : Reflect.deleteProperty(globalThis, key);
});

async function input(label: string, value: string) {
    const node = document.querySelector<HTMLInputElement>(`input[aria-label="${label}"]`);
    expect(node, `Missing input: ${label}`).toBeTruthy();
    await act(async () => {
        Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(node!, value);
        node!.dispatchEvent(new dom.Event("input", { bubbles: true }));
    });
}

async function submitForm() {
    await act(async () => document.querySelector("form")!.dispatchEvent(new dom.Event("submit", { bubbles: true, cancelable: true })));
}

test("page 模式：通过 referralLink 生成的 /register?ref= 预填推广码，登录不显示也不发送", async () => {
    const url = new URL(referralLink("ab23cd45", "http://localhost"));
    expect(url.pathname).toBe("/register");
    expect(url.searchParams.get("ref")).toBe("ab23cd45");

    useAuthSettingsStore.setState({ settings: { ...baseSettings, loginMode: "page" }, status: "ready", loadedAt: Date.now() });
    const host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);

    await act(async () => {
        root!.render(
            <MotionConfig reducedMotion="always">
                <antd.ConfigProvider theme={{ token: { motion: false } }}>
                    <MemoryRouter initialEntries={[url.pathname + url.search]}>
                        <LocationProbe />
                        <Routes>
                            <Route element={<AuthScene />}>
                                <Route path="/register" element={<AuthRoutePanel view="register" />} />
                                <Route path="/login" element={<AuthRoutePanel view="login" />} />
                            </Route>
                            <Route path="/" element={<div data-home>home</div>} />
                        </Routes>
                    </MemoryRouter>
                </antd.ConfigProvider>
            </MotionConfig>,
        );
    });

    // 登录阶段：不显示推广码输入框，提交登录请求不带 referralCode
    expect(document.querySelector('input[aria-label="推广码（选填）"]')).toBeNull();
    await input("用户名 / 邮箱", "new-user");
    await input("密码", "local-test-only-password");
    await act(async () => document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
    await submitForm();

    expect(writes[0]?.path).toBe("/auth/login");
    expect(writes[0]?.body.referralCode).toBeUndefined();

    // 进入注册视图：首次渲染即自动预填格式化后的推广码
    const refInput = document.querySelector<HTMLInputElement>('input[aria-label="推广码（选填）"]');
    expect(refInput).toBeTruthy();
    expect(refInput!.value).toBe("AB23CD45");

    // 清空后 rerender 不恢复旧值
    await input("推广码（选填）", "");
    expect(refInput!.value).toBe("");
    await act(async () => {
        root!.render(
            <MotionConfig reducedMotion="always">
                <antd.ConfigProvider theme={{ token: { motion: false } }}>
                    <MemoryRouter initialEntries={[url.pathname + url.search]}>
                        <LocationProbe />
                        <Routes>
                            <Route element={<AuthScene />}>
                                <Route path="/register" element={<AuthRoutePanel view="register" />} />
                                <Route path="/login" element={<AuthRoutePanel view="login" />} />
                            </Route>
                            <Route path="/" element={<div data-home>home</div>} />
                        </Routes>
                    </MemoryRouter>
                </antd.ConfigProvider>
            </MotionConfig>,
        );
    });
    expect(document.querySelector<HTMLInputElement>('input[aria-label="推广码（选填）"]')!.value).toBe("");

    await input("确认密码", "local-test-only-password");
    const agreement = document.querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    expect(agreement.checked).toBe(false);
    await act(async () => agreement.click());
    await submitForm();
    expect(writes[1]?.path).toBe("/auth/register");
    expect(writes[1]?.body.referralCode).toBeUndefined();
});

test("modal 模式：通过 referralLink 生成的 /register?ref= 跳转弹窗后预填并随注册提交", async () => {
    const url = new URL(referralLink("wx23ab45", "http://localhost"));
    useAuthSettingsStore.setState({ settings: { ...baseSettings, loginMode: "modal" }, status: "ready", loadedAt: Date.now() });
    const host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);

    await act(async () => {
        root!.render(
            <antd.ConfigProvider theme={{ token: { motion: false } }}>
                <MemoryRouter initialEntries={[url.pathname + url.search]}>
                    <LocationProbe />
                    <AuthDialogHost />
                    <Routes>
                        <Route element={<AuthScene />}>
                            <Route path="/register" element={<AuthRoutePanel view="register" />} />
                            <Route path="/login" element={<AuthRoutePanel view="login" />} />
                        </Route>
                        <Route path="/" element={<div data-home>home</div>} />
                    </Routes>
                </MemoryRouter>
            </antd.ConfigProvider>,
        );
    });
    // 等待 lazy AuthDialog 加载完成
    await act(async () => {
        await new Promise((r) => setTimeout(r, 80));
    });

    expect(document.querySelector("[data-location]")?.textContent).toBe("/");
    expect(window.sessionStorage.getItem("yingce:referral-code")).toBe("WX23AB45");
    expect(document.querySelector('input[aria-label="推广码（选填）"]')).toBeNull();

    await input("用户名 / 邮箱", "new-user");
    await input("密码", "local-test-only-password");
    await act(async () => document.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
    await submitForm();

    expect(writes[0]?.path).toBe("/auth/login");
    expect(writes[0]?.body.referralCode).toBeUndefined();

    const refInput = document.querySelector<HTMLInputElement>('input[aria-label="推广码（选填）"]');
    expect(refInput).toBeTruthy();
    expect(refInput!.value).toBe("WX23AB45");

    await input("确认密码", "local-test-only-password");
    const agreement = document.querySelector<HTMLInputElement>('input[type="checkbox"]')!;
    expect(agreement.checked).toBe(false);
    await act(async () => agreement.click());
    await submitForm();
    expect(writes[1]?.path).toBe("/auth/register");
    expect(writes[1]?.body.referralCode).toBe("WX23AB45");
    expect(window.sessionStorage.getItem("yingce:referral-code")).toBeNull();
});
