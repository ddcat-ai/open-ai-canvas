import { afterAll, afterEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

// 插件树视图（功能开放页的第三个视图：依赖树 + 批量开关）的渲染夹具。
// 单独一个进程跑：AntD / happy-dom 的全局对象会互相污染（同 ecommerce-admin-ui.harness.tsx 的做法）。
const dom = new Window({ url: "https://admin.example.com/admin/settings/features" });
const globals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    location: dom.location,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLAnchorElement: dom.HTMLAnchorElement,
    HTMLButtonElement: dom.HTMLButtonElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLSelectElement: dom.HTMLSelectElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    DOMParser: dom.DOMParser,
    ResizeObserver: dom.ResizeObserver,
    MutationObserver: dom.MutationObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    matchMedia: () => ({ matches: false, media: "", onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false }),
    IS_REACT_ACT_ENVIRONMENT: true,
    // 构建期注入的版本号（vite define）：管理台外壳会 import 到它（同 plugin-center-null-permissions.harness.tsx）。
    __APP_VERSION__: "test",
})) {
    globals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { MemoryRouter } = await import("react-router");
const { DEPLOY_MODULES, DEPLOY_PLUGIN_TREE } = await import("@/lib/deploy-modules.generated");
const { PluginTreeView } = await import("@/pages/admin/components/plugin-tree-view");
const { PluginTreeDrawer } = await import("@/pages/admin/components/plugin-tree-drawer");
const { default: FeatureAvailabilityPanel, featureTitleByKey } = await import("@/pages/admin/components/feature-availability-panel");
const { defaultFeatureAvailability } = await import("@/stores/use-user-store");

type FeatureAvailability = typeof defaultFeatureAvailability;

let host: HTMLDivElement | undefined;
let root: ReturnType<typeof createRoot> | undefined;

afterEach(async () => {
    await act(async () => root?.unmount());
    root = undefined;
    host?.remove();
    host = undefined;
    document.querySelectorAll(".ant-drawer").forEach((node) => node.remove());
    mock.restore();
});

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of globals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

/** 全开的运行期开关：先从「全开」出发，再按用例关掉某几个。 */
function features(overrides: Partial<FeatureAvailability> = {}): FeatureAvailability {
    return { ...defaultFeatureAvailability, ...overrides };
}

function mount(element: React.ReactElement): HTMLDivElement {
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    act(() => {
        // 插件树里有指向「Agent 运行时」页的链接 ⇒ 需要路由上下文。
        root!.render(
            <App>
                <MemoryRouter>{element}</MemoryRouter>
            </App>,
        );
    });
    return host;
}

const nodeById = (id: string) => DEPLOY_PLUGIN_TREE.nodes.find((node) => node.id === id)!;

/** 插件树视图（开关文案由「功能开放」面板注入：那里是文案的事实源）。 */
function tree(overrides: Partial<Parameters<typeof PluginTreeView>[0]> = {}) {
    return mount(<PluginTreeView nodes={DEPLOY_PLUGIN_TREE.nodes} modules={{ ...DEPLOY_MODULES }} features={features()} featureTitles={featureTitleByKey} onSelect={() => {}} {...overrides} />);
}

/** 面板里的一行（插件树的行与功能开放面板的行同一套词汇）。 */
function rowsOf(container: HTMLElement) {
    return Array.from(container.querySelectorAll<HTMLElement>("article.afp-row"));
}

test("树按插件分组渲染：四种节点状态与依赖连线都在", () => {
    // workbench 不在本档位 → 它是「本档位未装载」，依赖它的电商 Agent 因而是「缺少依赖」。
    const view = tree({ modules: { ...DEPLOY_MODULES, workbench: false } });
    const text = view.textContent ?? "";

    expect(text).toContain("电商 Agent");
    expect(text).toContain("创建台");
    expect(text).toContain("缺少依赖");
    expect(text).toContain("本档位未装载");
    expect(text).toContain("随档位装载");
    expect(text).toContain("依赖");

    // 未装载与装配型的节点不摆开关：点不动的开关只会让人反复试。
    const switchLabels = Array.from(view.querySelectorAll<HTMLButtonElement>('button[role="switch"]')).map((element) => element.getAttribute("aria-label"));
    expect(switchLabels).toContain("电商 Agent 的全部能力总开关");
    expect(switchLabels).not.toContain("创建台 的全部能力总开关");
    expect(switchLabels).not.toContain("方舟资产 的全部能力总开关");
});

test("依赖满足时插件是已开放，装配型插件不假装有开关", () => {
    const view = tree({ features: features({ ecommerceEnabled: true, ecommerceVideoEnabled: true, imageWorkbenchEnabled: true, videoWorkbenchEnabled: true }) });
    const text = view.textContent ?? "";
    expect(text).toContain("已开放");
    expect(text).not.toContain("缺少依赖");
    expect(text).not.toContain("本档位未装载");
    expect(text).toContain("随档位装载");
});

test("抽屉给出说明、提供的能力与前置依赖的开关", () => {
    mount(
        <PluginTreeDrawer
            node={nodeById("ecommerce")}
            nodes={DEPLOY_PLUGIN_TREE.nodes}
            modules={{ ...DEPLOY_MODULES }}
            features={features({ ecommerceEnabled: true, ecommerceVideoEnabled: false, imageWorkbenchEnabled: true, videoWorkbenchEnabled: true })}
            featureTitles={featureTitleByKey}
            open
            onClose={() => {}}
        />,
    );
    const drawer = document.querySelector(".ant-drawer");
    expect(drawer).not.toBeNull();
    const text = drawer?.textContent ?? "";

    expect(text).toContain("提供的能力");
    // 前置依赖：树的方向是「基石在上、应用插件在下」，抽屉里的措辞跟着走（03-R4）。
    expect(text).toContain("前置依赖");
    // 商品视频是嵌套子行，抽屉里必须能看到它与它绑的开关。
    expect(text).toContain("商品视频");
    expect(text).toContain("ecommerceVideoEnabled");
    // 前置插件（创建台）的能力开关也在抽屉里。
    expect(text).toContain("创建台");
    expect(text).toContain("imageWorkbenchEnabled");
    // 装配型能力没有运行期开关，只说明它是什么。
    expect(text).not.toContain("ark-assets");
});

test("折叠后依赖信息仍留在行内：窄屏退化成列表也不丢依赖", async () => {
    const view = tree();
    const openButtons = () => view.querySelectorAll<HTMLButtonElement>('button[aria-label$="：查看说明与依赖"]').length;
    const before = openButtons();

    // 依赖树方向（03-R4）：基石（创建台）在上，依赖它的应用插件（电商 Agent）缩进在下。
    // 有子节点的是基石那一行。
    const toggle = Array.from(view.querySelectorAll<HTMLButtonElement>("button")).find((element) => element.getAttribute("aria-label") === "创建台 的依赖");
    expect(toggle).toBeDefined();
    await act(async () => toggle!.click());

    expect(openButtons()).toBe(before - 1);
    expect(view.textContent ?? "").toContain("被 电商 Agent 依赖");
});

test("依赖树方向与「功能开放」页一致：基石在上，应用插件缩进在下", () => {
    const view = tree();

    // 「创建台」提供图片生成/视频生成能力，「电商 Agent」依赖它 ⇒ 电商 Agent 是创建台的子节点。
    const rows = rowsOf(view);
    const names = rows.map((row) => row.querySelector("strong")?.textContent ?? "");
    const baseIndex = names.indexOf("创建台");
    const appIndex = names.indexOf("电商 Agent");
    expect(baseIndex).toBeGreaterThanOrEqual(0);
    expect(appIndex).toBeGreaterThan(baseIndex);
    // 基石是根行（不缩进），应用插件缩进一行。
    expect(rows[baseIndex].classList.contains("is-tree-child")).toBe(false);
    expect(rows[appIndex].classList.contains("is-tree-child")).toBe(true);
});

test("插件总开关一次改掉该插件的全部能力开关，并回写共享状态", async () => {
    const { http } = await import("@/services/api/request");
    const { useUserStore } = await import("@/stores/use-user-store");

    const current = features({ ecommerceEnabled: true, ecommerceVideoEnabled: true, imageWorkbenchEnabled: true, videoWorkbenchEnabled: true });
    const patches: Array<Record<string, boolean>> = [];
    spyOn(http, "get").mockImplementation(() => Promise.resolve({ features: current }) as never);
    spyOn(http, "patch").mockImplementation((_url: string, body: Record<string, boolean>) => {
        patches.push(body);
        return Promise.resolve({ features: { ...current, ...body } }) as never;
    });
    useUserStore.setState({ features: current });

    // 插件视图是「功能开放」面板的第三个视图：整组开关走面板自己的写路径。
    mount(<FeatureAvailabilityPanel view="plugin" />);
    await act(async () => {});

    const toggle = host!.querySelector<HTMLButtonElement>('button[aria-label="电商 Agent 的全部能力总开关"]');
    expect(toggle).not.toBeNull();
    await act(async () => toggle!.click());
    await act(async () => {});

    // 整组开关必须覆盖该插件提供的**全部** flag（含商品视频这种嵌套子行）。
    expect(patches.length).toBe(1);
    expect(patches[0].ecommerceEnabled).toBe(false);
    expect(patches[0].ecommerceVideoEnabled).toBe(false);
    // 其余开关保持原值（面板一次提交整批可编辑开关，不会误伤别的能力）。
    expect(patches[0].imageWorkbenchEnabled).toBe(true);
    expect(patches[0].shortDramaEnabled).toBe(true);
    // 回写共享状态：前台入口与能力同一会话里一起消失，不必重新部署。
    expect(useUserStore.getState().features.ecommerceEnabled).toBe(false);
    expect(useUserStore.getState().features.ecommerceVideoEnabled).toBe(false);
});

// G-03-1：未装载插件的抽屉里不该有可点、且会真发 PATCH 的开关。
// 抽屉的写入口只有 onToggleCapability 一条（页面上它落到 PATCH /admin/settings/features），
// 这里用同一个 API 函数接管，断言「点它没有 PATCH 发出」。
test("未装载插件的抽屉：能力开关禁用，点它不发出任何 PATCH", async () => {
    const { http } = await import("@/services/api/request");
    const { updateAdminFeatureAvailability } = await import("@/services/api/auth");

    const patches: Array<Record<string, boolean>> = [];
    spyOn(http, "patch").mockImplementation((_url: string, body: Record<string, boolean>) => {
        patches.push(body);
        return Promise.resolve({ features: features() }) as never;
    });

    // workbench 在本档位未装载（personal 档位的形态）。
    mount(
        <PluginTreeDrawer
            node={nodeById("workbench")}
            nodes={DEPLOY_PLUGIN_TREE.nodes}
            modules={{ ...DEPLOY_MODULES, workbench: false }}
            features={features()}
            featureTitles={featureTitleByKey}
            open
            onClose={() => {}}
            onToggleCapability={(node, capability, enabled) => {
                if (!capability.feature) return;
                void updateAdminFeatureAvailability({ [capability.feature]: enabled } as never);
            }}
        />,
    );

    const switches = Array.from(document.querySelectorAll<HTMLButtonElement>('button[role="switch"]'));
    expect(switches.length).toBeGreaterThan(0);
    expect(switches.every((element) => element.disabled)).toBe(true);
    for (const element of switches) {
        await act(async () => element.click());
    }
    expect(patches.length).toBe(0);
    expect(document.querySelector(".ant-drawer")?.textContent ?? "").toContain("本档位未装载该插件");
});

test("已装载插件的抽屉：能力开关照常可切，并真的发出 PATCH", async () => {
    const { http } = await import("@/services/api/request");
    const { updateAdminFeatureAvailability } = await import("@/services/api/auth");

    const patches: Array<Record<string, boolean>> = [];
    spyOn(http, "patch").mockImplementation((_url: string, body: Record<string, boolean>) => {
        patches.push(body);
        return Promise.resolve({ features: features() }) as never;
    });

    mount(
        <PluginTreeDrawer
            node={nodeById("workbench")}
            nodes={DEPLOY_PLUGIN_TREE.nodes}
            modules={{ ...DEPLOY_MODULES }}
            features={features()}
            featureTitles={featureTitleByKey}
            open
            onClose={() => {}}
            onToggleCapability={(node, capability, enabled) => {
                if (!capability.feature) return;
                void updateAdminFeatureAvailability({ [capability.feature]: enabled } as never);
            }}
        />,
    );

    const switches = Array.from(document.querySelectorAll<HTMLButtonElement>('button[role="switch"]'));
    expect(switches.length).toBeGreaterThan(0);
    expect(switches.every((element) => !element.disabled)).toBe(true);
    await act(async () => switches[0].click());
    expect(patches.length).toBe(1);
});

test("核心插件节点说的是「随部署常驻」，不是「随档位装载」", () => {
    const view = tree();
    const coreRow = rowsOf(view).find((row) => (row.textContent ?? "").includes("Agent 执行体"));
    expect(coreRow).toBeDefined();
    const coreText = coreRow?.textContent ?? "";
    expect(coreText).toContain("随部署常驻");
    expect(coreText).not.toContain("随档位装载");
});

test("核心插件的抽屉说明也用同一句文案", () => {
    mount(<PluginTreeDrawer node={nodeById("agents-runtime")} nodes={DEPLOY_PLUGIN_TREE.nodes} modules={{ ...DEPLOY_MODULES }} features={features()} featureTitles={featureTitleByKey} open onClose={() => {}} />);
    const drawerText = document.querySelector(".ant-drawer")?.textContent ?? "";
    expect(drawerText).toContain("随部署常驻");
    expect(drawerText).not.toContain("随档位装载");
    expect(drawerText).not.toContain("关掉它得改部署档位");
});
