import { expect, test } from "bun:test";

test("模型行只保留选中高亮，价格使用独立的彩色标签", async () => {
    const [component, styles, workspace] = await Promise.all([
        Bun.file(new URL("../src/components/model-picker.tsx", import.meta.url)).text(),
        Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text(),
        Bun.file(new URL("../src/styles/workspace-product.css", import.meta.url)).text(),
    ]);
    expect(component).not.toContain("previewedModel");
    expect(component).not.toContain("onMouseEnter");
    expect(styles).not.toMatch(/canvas-model-picker-(?:brand|option)(?:\[[^\]]*\])?:hover/);
    expect(workspace).not.toContain(".canvas-model-picker-brand.is-active");
    expect(styles).toContain('.canvas-model-picker-brand[aria-pressed="true"]');
    expect(styles).toContain('.canvas-model-picker-option[aria-selected="true"]');
    expect(styles).toContain(".canvas-model-picker-option:focus-visible");
    const price = styles.match(/\.model-picker-price \{([^}]+)\}/)?.[1] || "";
    expect(price).toContain("color: var(--model-price-ink)");
    expect(price).toContain("font-weight: 600");
    expect(price).not.toContain("background:");
    expect(price).toContain("var(--status-warning");
    expect(price).not.toMatch(/#[0-9a-f]{3,8}/i);
    const badge = styles.match(/\.canvas-model-picker-option \.model-picker-price \{([^}]+)\}/)?.[1] || "";
    expect(badge).toContain("border-radius: var(--r-sm)");
    expect(badge).toContain("background: color-mix");
    expect(badge).toContain("padding: 0 var(--space-1)");
    expect(badge).toContain("line-height: var(--canvas-model-picker-detail-height)");
    expect(component).toContain('<Coins className="model-picker-price-icon" aria-hidden="true" />');
    expect(styles).toContain("--model-picker-selected-bg: var(--control-selected-bg)");
    expect(styles).toContain("--model-picker-check: var(--control-selected-fg)");
    expect(styles).toMatch(/\.canvas-model-picker-option\[aria-selected="true"\]\s*\{[^}]*background: var\(--model-picker-selected-bg\)/);
    expect(styles).toMatch(/\.canvas-model-picker-option-check\s*\{[^}]*background: var\(--model-picker-check\)/);
    expect(component).toContain('"--model-picker-selected-bg": theme.toolbar.activeBg');
    expect(component).toContain('"--model-picker-check": theme.node.activeStroke');
});

test("分组标题只占一行，单渠道模型和渠道行共用紧凑的锁定高度", async () => {
    const styles = await Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text();
    const title = styles.match(/\.canvas-model-picker-model-heading strong,\s*\.canvas-model-picker-option-name\s*\{([^}]+)\}/)?.[1] || "";
    expect(title).toContain("font-size: var(--fs-ui)");
    expect(title).toContain("font-weight: 600");
    expect(title).toContain("line-height: var(--canvas-model-picker-title-height)");
    const row = styles.match(/\.canvas-model-picker-model-heading,\s*\.canvas-model-picker-option\s*\{([^}]+)\}/)?.[1] || "";
    expect(row).not.toContain("var(--canvas-model-picker-row-height)");
    expect(styles).toMatch(/\.canvas-model-picker-model-heading\s*\{[^}]*min-height: var\(--button-height-sm\)/);
    expect(row).toContain("padding: var(--space-half) var(--space-2)");
    expect(styles).toMatch(/\.canvas-model-picker-option\s*\{[^}]*height: var\(--canvas-model-picker-row-height\)[^}]*max-height: var\(--canvas-model-picker-row-height\)[^}]*overflow: hidden/);
    expect(styles).toMatch(
        /:root body \.creation-model-picker-popover \.canvas-model-picker-option\s*\{[^}]*height: var\(--canvas-model-picker-row-height\) !important;[^}]*min-height: var\(--canvas-model-picker-row-height\) !important;[^}]*max-height: var\(--canvas-model-picker-row-height\) !important;/,
    );
    expect(styles).toMatch(/\.canvas-model-picker-model-heading > svg,\s*\.canvas-model-picker-option-title > svg\s*\{[^}]*flex: 0 0 var\(--canvas-model-picker-title-height\)/);
});

test("模型选择器沿用入口面板背景，保留局部过渡和减少动效设置", async () => {
    const [component, styles] = await Promise.all([Bun.file(new URL("../src/components/model-picker.tsx", import.meta.url)).text(), Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text()]);
    expect(component).toContain('"--model-picker-surface": theme.node.panel');
    expect(component).not.toContain("--model-picker-solid-surface");
    expect(styles).toContain("background: var(--model-picker-surface, var(--user-surface-raised, var(--popover))) !important;");
    expect(styles).not.toContain("--model-picker-solid-surface");
    expect(styles).not.toMatch(/(?:\.creation-model-picker-popover(?:\s+\*)?|\.canvas-composer-model-picker)[^{}]*\{[^}]*(?:animation|transition):\s*none !important/);
    expect(styles).toMatch(/\.model-picker-availability-pill\s*\{[^}]*transition:\s*transform/);
    expect(styles).toMatch(/@media \(prefers-reduced-motion: reduce\)\s*\{\s*\.model-picker-availability-pill\s*\{[^}]*transition: none !important/);
});

test("三级目录保持紧凑双栏，窄屏只显示当前分类与返回入口", async () => {
    const styles = await Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text();
    expect(styles).toMatch(/\.canvas-model-picker-menu\.is-model-list\s*\{[^}]*width: min\(640px, calc\(100vw - 24px\)\)/);
    expect(styles).toMatch(/\.canvas-model-picker-two-pane\s*\{[^}]*grid-template-columns: 224px minmax\(0, 1fr\)/);
    expect(styles).toMatch(/\.canvas-model-picker-brand-rail:has\([^)]+\)\)\s*\{[^}]*contain-intrinsic-block-size: 140px/);
    expect(styles).toMatch(/\.canvas-model-picker-option-heading\s*\{[^}]*height: var\(--canvas-model-picker-title-height\)/);
    expect(styles).not.toMatch(/\.canvas-model-picker-option-heading\s*\{[^}]*flex-wrap: wrap/);
    expect(styles).toMatch(/\.canvas-model-picker-channel-tags\s*\{[^}]*margin-top: var\(--space-half\)/);
    expect(styles).toMatch(/\.canvas-model-picker-option-check\s*\{[^}]*flex: 0 0 16px/);
    expect(styles).not.toMatch(/\.canvas-model-picker-option\[aria-selected="true"\][^{]*\{[^}]*(?:font-weight|padding|margin|border-width):/);
    const mobile = styles.split("@media (max-width: 720px)")[1];
    expect(mobile).toContain("width: min(400px, calc(100vw - 24px))");
    expect(mobile).toMatch(/\.canvas-model-picker-brand-rail\s*\{[^}]*display: none/);
    expect(mobile).toMatch(/\.canvas-model-picker-mobile-header\s*\{[^}]*display: flex/);
});

test("每次打开菜单都展开当前选中模型所属目录，无有效选中时显示一级目录", async () => {
    const component = await Bun.file(new URL("../src/components/model-picker.tsx", import.meta.url)).text();
    const opening = component.match(/const setPickerOpen = \(nextOpen: boolean\) => \{([\s\S]*?)\n    \};/)?.[1] || "";
    expect(opening).toContain("setActiveGroupKey(optionGroups.find((group) => group.models.some((item) => item.models.includes(current)))?.key ?? null)");
    expect(opening).not.toContain("setActiveGroupKey(null)");
});

test("选择模型关闭菜单并将焦点返还触发器，支持通过 Escape 和外部点击关闭", async () => {
    const component = await Bun.file(new URL("../src/components/model-picker.tsx", import.meta.url)).text();
    const selection = component.match(/onClick=\{\(\) => \{([\s\S]*?onChange\(model\)[\s\S]*?)\}\}/)?.[1] || "";
    expect(selection).toContain("onChange(model)");
    expect(selection).toContain("setOpen(false)");
    expect(selection).toContain("focus()");
    expect(component).toContain('event.key === "Escape"');
    expect(component).toContain('window.addEventListener("pointerdown", closeOnOutsidePointer, true)');
});

test("ModelPicker 样式独立加载，所有入口继承可用高度约束", async () => {
    const [application, globals, pickerStyles, component] = await Promise.all([
        Bun.file(new URL("../src/application.tsx", import.meta.url)).text(),
        Bun.file(new URL("../src/styles/globals.css", import.meta.url)).text(),
        Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text(),
        Bun.file(new URL("../src/components/model-picker.tsx", import.meta.url)).text(),
    ]);

    expect(application).toContain('import "./styles/shared/model-picker.css";');
    expect(globals).not.toContain("canvas-model-picker");

    const menu = pickerStyles.match(/\.canvas-model-picker-menu\s*\{([^}]+)\}/)?.[1] || "";
    expect(menu).toMatch(/display:\s*flex\s*;/);
    expect(menu).toMatch(/flex-direction:\s*column\s*;/);
    expect(menu).toContain("height: calc(var(--canvas-model-picker-available-height) - var(--space-6))");
    expect(menu).toContain("min-height: 0");
    expect(menu).toContain("--canvas-model-picker-title-height: calc(var(--space-4) + var(--space-half))");
    expect(menu).toContain("--canvas-model-picker-detail-height: calc(var(--fs-label) + var(--space-1))");
    expect(menu).toContain("--canvas-model-picker-row-height: calc(var(--canvas-model-picker-title-height) + 2 * var(--canvas-model-picker-detail-height) + 4 * var(--space-half))");
    const maxHeight = menu.match(/max-height:\s*([^;]+);/)?.[1] || "";
    expect(maxHeight).toContain("min(");
    expect(maxHeight).toContain("100dvh");
    expect(maxHeight).toContain("var(--canvas-model-picker-available-height)");
    expect(menu).toMatch(/overflow-y:\s*auto\s*;/);
    expect(component).toContain('"--canvas-model-picker-available-height": `${availableHeight}px`');

    // portal 和工作区覆盖只负责外观，不能重新取消共享菜单的高度或滚动限制。
    const overrides = [...pickerStyles.matchAll(/[^{}]*\.creation-model-picker-menu(?:\.is-(?:brand|model)-list)?\s*\{([^}]+)\}/g)];
    expect(overrides.length).toBeGreaterThan(0);
    for (const [, declarations] of overrides) {
        expect(declarations).not.toMatch(/(?:max-)?height\s*:/);
        expect(declarations).not.toMatch(/overflow(?:-y)?\s*:\s*visible/);
    }
});

test("模型和渠道分别滚动，外层双栏不被长列表撑高", async () => {
    const pickerStyles = await Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text();
    const modelList = pickerStyles.match(/\.canvas-model-picker-menu\.is-model-list\s*\{([^}]+)\}/)?.[1] || "";
    expect(modelList).toMatch(/overflow:\s*hidden\s*;/);

    const twoPane = pickerStyles.match(/\.canvas-model-picker-two-pane\s*\{([^}]+)\}/)?.[1] || "";
    expect(twoPane).toMatch(/grid-template-rows:\s*minmax\(0,\s*1fr\)\s*;/);
    expect(twoPane).toMatch(/min-height:\s*0\s*;/);
    expect(twoPane).toMatch(/overflow:\s*hidden\s*;/);
    expect(twoPane).not.toMatch(/align-items:\s*(?:start|flex-start)/);

    const brandRail = pickerStyles.match(/\.canvas-model-picker-menu\.is-model-list\s+\.canvas-model-picker-brand-rail\s*\{([^}]+)\}/)?.[1] || "";
    const modelPane = pickerStyles.match(/\.canvas-model-picker-model-pane\s*\{([^}]+)\}/)?.[1] || "";
    const channelList = pickerStyles.match(/\.canvas-model-picker-channel-list\s*\{([^}]+)\}/)?.[1] || "";
    expect(channelList).toContain("grid-auto-rows: var(--canvas-model-picker-row-height)");
    expect(channelList).toContain("align-content: start");
    const description = pickerStyles.match(/\.canvas-model-picker-description\s*\{([^}]+)\}/)?.[1] || "";
    expect(description).toMatch(/overflow: hidden/);
    expect(description).toMatch(/text-overflow: ellipsis/);
    expect(description).toMatch(/white-space: nowrap/);
    expect(description).toContain("line-height: var(--canvas-model-picker-detail-height)");
    const tags = pickerStyles.match(/\.canvas-model-picker-channel-tags\s*\{\s*display:[^}]+\}/)?.[0] || "";
    expect(tags).toContain("max-height: var(--canvas-model-picker-detail-height)");
    expect(tags).toContain("overflow: hidden");
    for (const pane of [brandRail, modelPane]) {
        expect(pane).toMatch(/min-height:\s*0\s*;/);
        expect(pane).toMatch(/overflow-x:\s*hidden\s*;/);
        expect(pane).toMatch(/overflow-y:\s*auto\s*;/);
    }
});
