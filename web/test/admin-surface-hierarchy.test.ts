// 02-17：管理台新页面的**信息层级与窄屏可用性**守卫——不许退回「徽章堆砌 + 空控件占版面 + 窄屏横向滚」。
//
// 真机点验发现的问题（用户原话：「有点抽象」「是在堆砌」「手机端很拥挤」「尽量不要滑动，一个屏幕搞定」）：
//   - 一个执行 Agent 顶上四五个同权重的徽章（「内置执行体」「已接入生产路径」「未配置模型」「尚未配置」），
//     同一个事实说了两遍，管理员扫不出「现在该做什么」；
//   - 还没绑定渠道的执行体，照样摆着「默认模型」下拉与整块「允许模型范围」（空的）；
//   - 内部标识（入口文件 runtime.mjs、适配器 key）混在主视图里；
//   - Key 清单是 8 列宽表格：窄屏只能横向滚，操作列点不到；
//   - 页面越往下越长，细节全摊在页面上，��面自己会滚。
//
// 本文件守**结构**（审美无法机器判定，但「别再堆回去」「窄屏别横向滚」「页面别自己滚」可以）：
//   1) 一行一状态：清单行至多一个状态标记；
//   2) 不适用就不摆控件：模型相关控件必须被「有没有绑渠道」守卫；
//   3) 内部标识只进折叠区；
//   4) 清单不用需要横向滚动的宽表格；
//   5) 设置进抽屉（页面本身不滚）；
//   6) 颜色一律走 admin token，不写死色值。
//
// 反事实：把实现文件换回改动前，判据会同时转红（见交付说明里的复现命令）。
// 已知脆弱性：这些是源码文本断言——重构改名（如 AgentRuntimeDetail 换名）会误红；
// 真正的样式回归（间距、对比度）不红，那部分由真机点验 + pending-test 清单兜底。
// 明暗双态未进本门禁（文本断言判不了对比度）：交付时须真机各看一档。
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { buildDependencyTree, type FeatureRow } from "../src/pages/admin/components/feature-availability-panel.tsx";

const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
const readSource = (relative: string) => readFileSync(join(SRC_ROOT, relative), "utf8");

const RUNTIME_CARD = readSource("pages/admin/components/agent-runtime-card.tsx");
const RUNTIME_PAGE = readSource("pages/admin/agent-runtimes-page.tsx");
const API_KEY_PAGE = readSource("pages/admin/settings/system-channel-api-key-page.tsx");
const FEATURE_PANEL = readSource("pages/admin/components/feature-availability-panel.tsx");

/** 清单行那段源码（到详情组件之前）：行里有什么，判据就看什么。 */
function rowSource() {
    const start = RUNTIME_CARD.indexOf("export function AgentRuntimeRow");
    const end = RUNTIME_CARD.indexOf("export function AgentRuntimeDetail");
    assert.ok(start > 0 && end > start, "没解析出清单行源码，判据本身失效");
    return RUNTIME_CARD.slice(start, end);
}

test("一行一状态：清单行至多一个状态标记", () => {
    const row = rowSource();
    const markers = (row.match(/<AdminStatusBadge/g) || []).length;
    assert.equal(markers, 1, `清单行只允许一个状态标记，实际 ${markers} 个（多徽章 = 同一事实说多遍）`);
    assert.ok(row.includes("state.label"), "状态词必须仍然显示");
    assert.ok(RUNTIME_PAGE.includes("runtimes.map"), "清单按分组逐行渲染，不隐藏未接入的候选");
});

test("不适用就不摆控件：模型相关控件被「绑没绑渠道」守卫", () => {
    assert.ok(RUNTIME_CARD.includes("hasChannel"), "必须按是否绑定渠道决定要不要摆模型控件");
    const guardAt = RUNTIME_CARD.indexOf("{hasChannel ? (");
    const scopeAt = RUNTIME_CARD.indexOf("允许模型范围");
    const modelAt = RUNTIME_CARD.indexOf("默认模型", guardAt);
    assert.ok(guardAt > 0, "必须有一处「绑了渠道才显示」的守卫");
    assert.ok(scopeAt > guardAt, "允许模型范围必须落在守卫里");
    assert.ok(modelAt > guardAt, "默认模型必须落在守卫里");
});

test("内部标识只出现在折叠的技术详情里", () => {
    const detailsAt = RUNTIME_CARD.indexOf("<details");
    assert.ok(detailsAt > 0, "技术详情必须收进折叠区");
    assert.ok(RUNTIME_CARD.includes("{technical.map("), "技术详情必须渲染那份内部标识清单");
    // 内部标识只允许出现在 technical 那份清单里；清单之外再出现就是漏进主视图。
    const listAt = RUNTIME_CARD.indexOf("const technical = [");
    const listEnd = RUNTIME_CARD.indexOf("].filter(Boolean);", listAt);
    assert.ok(listAt > 0 && listEnd > listAt, "没解析出内部标识清单，判据本身失效");
    const outside = RUNTIME_CARD.slice(0, listAt) + RUNTIME_CARD.slice(listEnd);
    for (const internal of ["runtime.entry", "runtime.adapterKey", "runtime.detectedVersion"]) {
        assert.ok(!outside.includes(internal), `${internal} 是内部标识，只该在技术详情的清单里出现`);
        assert.ok(RUNTIME_CARD.includes(internal), `${internal} 仍需在技术详情里可查`);
    }
    // CLI 命令名与最低版本是管理员要照着装的，可以出现在「下一步」指引里（那是行动指引，不是内部标识）。
    assert.ok(RUNTIME_CARD.includes("runtime.cliCommand"), "CLI 命令名要能在下一步指引里说清");
    assert.ok(RUNTIME_CARD.includes("runtime.minVersion"), "最低版本要能在下一步指引里说清");
    assert.ok(!outside.includes("runtime.channelName"), "渠道名要从渠道清单查，不从运行时记录里抄");
});

test("Key 清单不用需要横向滚动的宽表格", () => {
    assert.ok(!API_KEY_PAGE.includes("scroll: { x:"), "窄屏不能靠横向滚动看表格（操作列会点不到）");
    assert.ok(!API_KEY_PAGE.includes("AdminDataTable"), "Key 清单改成响应式行，不用宽表格");
    assert.ok(!API_KEY_PAGE.includes("overflow-x-auto"), "窄屏不要横向滚动容器");
    assert.ok(API_KEY_PAGE.includes("吊销"), "操作必须仍然在清单里");
});

test("设置进抽屉：页面本身不滚、不摊开", () => {
    assert.ok(RUNTIME_PAGE.includes("AdminDrawer"), "执行体设置必须进抽屉");
    assert.ok(API_KEY_PAGE.includes("AdminDrawer"), "Key 明细必须进抽屉");
    // 详情组件在页面里只出现一次，且必须落在抽屉内部。
    const detailAt = RUNTIME_PAGE.indexOf("AgentRuntimeDetail runtime={opened}");
    assert.ok(detailAt > 0, "详情组件必须挂在选中的那一项上");
    const drawerAt = RUNTIME_PAGE.indexOf("<AdminDrawer");
    assert.ok(drawerAt > 0 && detailAt > drawerAt, "详情组件只能在抽屉里出现");
    assert.equal(RUNTIME_PAGE.split("<AgentRuntimeDetail").length - 1, 1, "详情组件不得同时摊在页面上");
});

test("状态色一律走 admin token，不写死色值", () => {
    for (const [name, source] of [
        ["agent-runtime-card", RUNTIME_CARD],
        ["agent-runtimes-page", RUNTIME_PAGE],
        ["system-channel-api-key-page", API_KEY_PAGE],
    ] as const) {
        assert.ok(!/#[0-9a-fA-F]{3,8}\b/.test(source), `${name} 不得写死颜色，走 --admin-* token`);
        assert.ok(!/rgb\(/.test(source), `${name} 不得写死 rgb 色值`);
        assert.ok(!/hsl\(/.test(source), `${name} 不得写死 hsl 色值`);
    }
    assert.ok(RUNTIME_PAGE.includes("var(--admin-text-secondary)"), "正文层级要靠 token 的明度差");
});

test("窄屏不靠固定宽度排版", () => {
    assert.ok(!/style=\{\{[^}]*width:\s*\d{3,}/.test(RUNTIME_CARD + API_KEY_PAGE), "不要写死几百像素的宽度，窄屏会挤爆");
    assert.ok(RUNTIME_CARD.includes("truncate"), "长文本要能截断而不是撑破");
    assert.ok(RUNTIME_CARD.includes("md:grid-cols-"), "清单要按断点折行：窄屏两列、宽屏五列");
});

// —— 功能开放页（/admin/settings/features）——
// 真机点验发现的问题（用户截图）：一行三四个同权重标记（状态胶囊 + 橙色警告整行 + 灰开关 +
// 位置胶囊 + 描述），8 行里 6 行重复同一句「本档位未装载该模块，需换部署档位才能开放」，
// 每行 3–4 行文字 → 页面自己越滚越长。
// 改法（按「清单一屏放下、细节进抽屉」）：行内只留名称 + 前台位置 + 状态 + 开关，
// 说明 / 依赖明细 / 配置链接收进抽屉；不适用就不摆开关。
test("功能开放：一行一事实，重复的警告整行不再摊在行里", () => {
    const rowBlock = FEATURE_PANEL.slice(FEATURE_PANEL.indexOf("function FeatureRowView"), FEATURE_PANEL.indexOf("function FeatureDetailDrawer"));
    assert.ok(rowBlock.length > 0, "没解析出行视图源码，判据本身失效");
    // 行内不再有「未装载 / 缺依赖」的橙色警告整行（同一事实已由状态胶囊表达）。
    assert.ok(!rowBlock.includes("afp-row-warning"), "警告整行必须搬进抽屉，别在行里再说一遍");
    // 行的说明文字（description）不在行内，只在抽屉里。
    assert.ok(!rowBlock.includes("row.description"), "行内不摊说明文字");
    assert.ok(FEATURE_PANEL.includes("afp-detail-desc"), "说明文字进抽屉");
});

test("功能开放：不适用就不摆开关（未装载 / 上级未开启的行不给开关）", () => {
    const rowBlock = FEATURE_PANEL.slice(FEATURE_PANEL.indexOf("function FeatureRowView"), FEATURE_PANEL.indexOf("function FeatureDetailDrawer"));
    assert.ok(rowBlock.includes('const switchable = state !== "blocked" && state !== "notLoaded";'), "开关必须被「这一行真的能改」守卫");
    assert.ok(rowBlock.includes("{switchable ? ("), "不可改的行不摆开关");
    assert.ok(rowBlock.includes("disabled={savingKey !== null}"), "开关的禁用只跟保存中状态走");
});

test("功能开放：细节进抽屉，页面本身不摊开", () => {
    assert.ok(FEATURE_PANEL.includes("AdminDrawer"), "行详情必须进抽屉");
    const drawerBlock = FEATURE_PANEL.slice(FEATURE_PANEL.indexOf("function FeatureDetailDrawer"));
    assert.ok(drawerBlock.includes("row.description"), "说明文字在抽屉里");
    assert.ok(drawerBlock.includes("featureRowLink(row, state)"), "配置链接在抽屉里");
    assert.ok(drawerBlock.includes("afp-row-warning"), "未装载说明与依赖明细在抽屉里");
    // 前台位置不再用胶囊造型（不可点的胶囊会让人以为能点）。
    const css = readSource("pages/admin/components/feature-availability-panel.css");
    const locationBlock = css.slice(css.indexOf(".afp-location {"), css.indexOf(".afp-location {") + 400).split("}")[0];
    assert.ok(!locationBlock.includes("border-radius"), "前台位置改成次级文字，不做胶囊");
    assert.ok(locationBlock.includes("afp-text-muted") || locationBlock.includes("text-muted"), "前台位置用次级文字色");
});

test("功能开放：一屏放下：分组不占说明行、行高收紧", () => {
    // 分组说明不占版面（走 title 悬停），否则 13 行放不完一屏。
    // 面板里有两类分组头（分组视图的功能组、插件视图的插件组），这里只查**功能组**那一类。
    const headers = [...FEATURE_PANEL.matchAll(/<header className="afp-group-header">[\s\S]*?<\/header>/g)].map((match) => match[0]);
    const groupHeader = headers.find((header) => header.includes("group.description")) ?? "";
    assert.ok(groupHeader !== "", "要能找到功能组的分组头");
    assert.ok(!groupHeader.includes("<p>{group.description}</p>"), "分组说明不单独占一行");
    assert.ok(groupHeader.includes("title={group.description}"), "分组说明改为悬停可见，不丢信息");
    const css = readSource("pages/admin/components/feature-availability-panel.css");
    const rowBlock = css.slice(css.indexOf(".afp-row {"), css.indexOf(".afp-row {") + 400);
    assert.ok(!rowBlock.includes("var(--space-3) var(--space-4)"), "行上下内边距别用 space-3（行高会超一屏）");
    assert.ok(rowBlock.includes("var(--space-1) var(--space-4)"), "行内边距收紧到 space-1");
});

// —— 窄屏页头收敛（方向 A）——
// 真机点验发现的问题（用户截图）：手机端顶部 159px 全是控件与说明、零条实际功能，
// 与下面「每行都有内容有状态」的行相比显得过于单调（用户原话：「像秃顶」）。
// 依据知识库《专注界面元素草图》「每状态只呈现该状态该有的元素」、
// 《同批界面横向对照》「按使用频率决定显示与收起」「控件分区而非平铺」。
test("窄屏页头收敛：说明不独占一行、桌面专属控件不常驻", () => {
    const shell = readSource("pages/admin/components/admin-shell.tsx");
    const adminCss = readSource("styles/admin-ui.css");

    // 说明只有一个元素（不能渲染两份给读屏器念两遍）。
    const descCount = (shell.match(/admin-page-description/g) || []).length;
    assert.equal(descCount, 1, "页头说明只能有一个元素，不能宽屏窄屏各渲染一份");

    // 窄屏：说明压成一行次级文字，不独占一行。
    const narrow = adminCss.slice(adminCss.indexOf("@media (max-width: 767px)"), adminCss.indexOf("@media (max-width: 767px)") + 1600);
    assert.ok(narrow.includes(".admin-page-description"), "窄屏必须给说明定窄屏形态");
    assert.ok(narrow.includes("-webkit-line-clamp: 1"), "窄屏说明压成一行，别撑出第二行");

    // 窄屏：密度按钮是桌面概念（窄屏本来就是紧凑行距），不该常驻。
    // 规则写在唯一源处（admin-chrome.css，与基础规则同处），否则会被后加载的样式盖掉。
    const chromeCss = readSource("pages/admin/theme/admin-chrome.css");
    const densityNarrow = chromeCss.slice(chromeCss.indexOf("@media (max-width: 767px)"), chromeCss.indexOf("@media (max-width: 767px)") + 600);
    assert.ok(densityNarrow.includes(".admin-density-toggle"), "窄屏要给密度按钮定隐藏规则");
    assert.ok(/admin-density-toggle\s*\{[^}]*display:\s*none/.test(densityNarrow), "窄屏隐藏密度按钮");

    // 窄屏：页头横排（标题 + 计数/刷新同一行），不再竖排成两层。
    assert.ok(/admin-page-header\s*\{[^}]*flex-direction:\s*row/.test(narrow), "窄屏页头要横排，别让计数另起一行");
    assert.ok(narrow.includes(".admin-page-actions"), "窄屏要给状态区定同行规则");
    // 页头这一行要允许换行：标题连 120px 都留不出时（手机竖屏），操作区整块换到下一行并占满宽度。
    // 实测 393px：操作区挤在标题右侧只剩一条窄缝——状态组向左压到标题上，主题切换被挤成单独一行。
    assert.ok(/admin-page-header\s*\{[^}]*flex-wrap:\s*wrap/.test(narrow), "窄屏页头要允许换行，操作区才挪得到下一行");
    assert.ok(/admin-page-header > :first-child\s*\{[^}]*flex:\s*1 1 120px/.test(narrow), "标题块要从固定预算起步，操作区才知道何时放不下");
    assert.ok(/admin-page-actions\s*\{[^}]*flex-wrap:\s*wrap/.test(narrow), "窄屏页头行要允许换行，搜索框才有地方独占一行");
    // 搜索框「独占一行」与「页头行允许换行」是一对：少一个，最左的控件就会被挤出屏幕。
    const searchCss = readSource("pages/admin/components/admin-global-search.css");
    assert.ok(/admin-global-search\s*\{[^}]*flex-basis:\s*100%/.test(searchCss), "窄屏搜索框要独占一行");
    assert.ok(/admin-global-search\s*\{[^}]*order:\s*10/.test(searchCss), "窄屏搜索框要排在状态区之后");
    // 搜索框总是独占一行，不能占「与标题同排」的宽度预算；操作区只按状态 + 主题切换的需要占宽。
    const searchNarrow = searchCss.slice(searchCss.lastIndexOf("@media (max-width: 767px)"));
    assert.ok(/admin-page-actions\s*\{[^}]*width:\s*max-content/.test(searchNarrow), "操作区只按需要占宽，放得下才与标题同排");
    assert.ok(/admin-global-search\s*\{[^}]*contain:\s*inline-size/.test(searchNarrow), "搜索框不占同排的宽度预算");
    // 状态区与主题切换同一行：带「缺少依赖」计数放不下时组内自己换行，不把主题切换挤成单独一行。
    const featureCss = readSource("pages/admin/components/feature-availability-panel.css");
    assert.ok(/admin-feature-head-status\s*\{[^}]*flex-wrap:\s*wrap/.test(featureCss), "状态区放不下时要组内换行");
    assert.ok(/admin-feature-head-status\s*\{[^}]*max-width:\s*calc\(100% - var\(--admin-control-h\)/.test(featureCss), "状态区要给主题切换留出位置");

    // 窄屏：面包屑前缀（分组名 + 分隔符）隐藏——标题已是页面名，前缀冗余。
    assert.ok(/admin-page-location-section:first-child/.test(chromeCss), "窄屏要隐藏面包屑前缀");
});

test("功能开放的计数与刷新并进页头，页内不再堆说明行", () => {
    // 命令条从面板里移走：计数与刷新由页头 actions 槽位渲染。
    assert.ok(!FEATURE_PANEL.includes("admin-feature-command-bar"), "页内不再单独摆命令条");
    assert.ok(FEATURE_PANEL.includes("onStatusChange"), "面板必须把状态摘要上报给页头");
    // 页头槽位确实渲染了计数与刷新（页头状态区在页面文件里，不在面板里）。
    const routes = readSource("pages/admin/admin-route-pages.tsx");
    assert.ok(routes.includes("admin-feature-head-status"), "页头 actions 槽位渲染状态区");
    assert.ok(routes.includes("已开放"), "页头要显示已开放计数");
    assert.ok(routes.includes('aria-label="刷新状态"'), "页头要留刷新入口");
});

test("面板的 hook 无条件调用：上报用的 effect 排在提前 return 之前", () => {
    // 反例（真出过）：上报用的 useEffect 排在「加载中/读不到」的提前 return 之后，
    // 加载态渲染的 hook 数量与就绪态不一致 → React error #310（页面整页白屏）。
    const reportAt = FEATURE_PANEL.indexOf("onStatusChange?.({");
    assert.ok(reportAt > 0, "没找到上报 effect");
    const earlyReturnAt = FEATURE_PANEL.indexOf("if (loading && !draftFeatures)");
    assert.ok(earlyReturnAt > 0, "没找到加载态的提前 return");
    assert.ok(reportAt < earlyReturnAt, "上报 effect 必须排在所有提前 return 之前（hook 顺序不能随渲染状态变）");
});

// —— 依赖关系驱动的两种视图 ——
// 需求：功能开放页按「模块之间的直接依赖关系」重新设计，并提供两种可切换的视图：
//   依赖视图（树 + 类型标签）与分组视图（分组 + 依赖标签）。
// 不变量：依赖关系必须来自各功能自己声明的 requires / children，渲染层不得另立一份表。
test("依赖树从各功能自己声明的依赖推导，不在渲染层另立依赖表", () => {
    assert.ok(FEATURE_PANEL.includes("export function buildDependencyTree"), "必须导出依赖树推导函数（可被门禁直接验证）");
    // 只取函数体（到下一个顶层 function 为止），别把后面的功能声明算进来。
    const treeStart = FEATURE_PANEL.indexOf("export function buildDependencyTree");
    const treeEnd = FEATURE_PANEL.indexOf("\nfunction ", treeStart);
    const treeBlock = FEATURE_PANEL.slice(treeStart, treeEnd > 0 ? treeEnd : undefined);
    // 树只能读 row.requires / row.children / parentByKey，不得写死具体功能名。
    assert.ok(treeBlock.includes("row.requires"), "依赖树读各功能声明的 requires");
    assert.ok(treeBlock.includes("row.children"), "依赖树读各功能声明的子开关");
    for (const hardcoded of ["teamsEnabled", "ecommerceEnabled", "creditsEnabled", "imageWorkbenchEnabled", "videoWorkbenchEnabled", "ecommerceVideoEnabled"]) {
        assert.ok(!treeBlock.includes(hardcoded), `依赖树不得写死 ${hardcoded}（依赖关系要来自声明）`);
    }
    // 渲染层同样不得写死依赖。
    const renderStart = FEATURE_PANEL.indexOf("function FeatureRowView");
    const renderEnd = FEATURE_PANEL.indexOf("\nfunction ", renderStart + 10);
    const renderBlock = FEATURE_PANEL.slice(renderStart, renderEnd > 0 ? renderEnd : undefined);
    for (const hardcoded of ["teamsEnabled", "ecommerceEnabled", "creditsEnabled", "imageWorkbenchEnabled", "videoWorkbenchEnabled"]) {
        assert.ok(!renderBlock.includes(hardcoded), `行渲染不得写死 ${hardcoded}`);
    }
});

test("功能开放有三种可切换的视图：依赖视图（树+类型标签）、分组视图（分组+依赖标签）与插件视图（部署插件树）", () => {
    // 视图切换由页面持有（与 Agent 记忆页的视图切换同一模式）。
    const routes = readSource("pages/admin/admin-route-pages.tsx");
    assert.ok(routes.includes("AdminSegmented<FeatureView>"), "页头要有视图切换控件");
    assert.ok(routes.includes('value: "dependency"'), "提供依赖视图");
    assert.ok(routes.includes('value: "group"'), "提供分组视图");
    assert.ok(routes.includes('value: "plugin"'), "提供插件视图");
    assert.ok(routes.includes("view={view}"), "视图状态要传给面板");
    // 各视图各自带对方缺的那类信息。
    assert.ok(FEATURE_PANEL.includes("afp-type-label"), "依赖视图要标类型");
    assert.ok(FEATURE_PANEL.includes("afp-dep-label"), "分组视图要标依赖");
    assert.ok(FEATURE_PANEL.includes("buildDependencyTree(allFeatureRows)"), "依赖视图用依赖树渲染");
    assert.ok(FEATURE_PANEL.includes('view === "dependency"'), "各视图按模式分别渲染");
    assert.ok(FEATURE_PANEL.includes('view === "plugin"'), "插件视图按模式单独渲染");
    assert.ok(FEATURE_PANEL.includes("PluginTreeView"), "插件视图渲染部署插件树");
});

test("依赖树的行为：前置在上、被依赖缩进在下、每个功能只出现一次", () => {
    // 用一组与真实声明同构的依赖来验证算法本身（真实声明由上面的源码断言守着）。
    // 注意 rows 要是**展平后**的列表（子开关也在里面），与真实调用一致。
    const ecommerceVideo = { key: "ecommerceVideoEnabled", title: "商品视频", requires: [{ key: "videoWorkbenchEnabled", effect: "不能生成商品视频" }] };
    const rows = [
        { key: "creditsEnabled", title: "积分计费" },
        { key: "teamsEnabled", title: "团队空间", requires: [{ key: "creditsEnabled", effect: "空间积分不可用" }] },
        { key: "imageWorkbenchEnabled", title: "图片生成" },
        { key: "videoWorkbenchEnabled", title: "视频生成" },
        {
            key: "ecommerceEnabled",
            title: "电商 Agent",
            requires: [
                { key: "imageWorkbenchEnabled", effect: "不能生成商品图" },
                { key: "videoWorkbenchEnabled", effect: "不能生成商品视频" },
            ],
        },
        ecommerceVideo,
    ] as unknown as FeatureRow[];

    const tree = buildDependencyTree(rows);
    const keys = tree.map((node) => node.row.key);
    // 每个功能只出现一次（树不能把同一功能复制到多个前置下面）。
    assert.equal(new Set(keys).size, keys.length, "同一功能不能在依赖树里出现多次");
    assert.equal(keys.length, rows.length, "依赖树必须包含全部功能");

    const depthOf = (key: string) => tree.find((node) => node.row.key === key)?.depth ?? -1;
    const parentOf = (key: string) => tree.find((node) => node.row.key === key)?.parentKey;
    // 前置在上（层级更浅）、被依赖的在下（层级更深）。
    assert.ok(depthOf("creditsEnabled") < depthOf("teamsEnabled"), "前置功能应在被依赖的功能之上");
    assert.equal(parentOf("teamsEnabled"), "creditsEnabled", "依赖者应挂在它的前置下面");
    assert.ok(depthOf("ecommerceEnabled") > 0, "有前置依赖的功能应缩进");
    // 多前置时：只挂一条边，其余进 extraRequired（不丢依赖）。
    const ecommerce = tree.find((node) => node.row.key === "ecommerceEnabled");
    const extra = ecommerce?.extraRequired ?? [];
    assert.equal(extra.length + 1, 2, "两个前置：一条进树层级，另一条进 extraRequired（都不能丢）");
    assert.ok(extra.includes("imageWorkbenchEnabled") || extra.includes("videoWorkbenchEnabled"), "extraRequired 里是另一个前置");
    // 被依赖的优先级：共享前置（被更多功能依赖）上升为父，其余进 extraRequired。
    assert.equal(parentOf("ecommerceEnabled"), "videoWorkbenchEnabled", "电商 Agent 应挂在共享前置（视频生成）下面");
    assert.deepEqual(extra, ["imageWorkbenchEnabled"], "另一个前置进 extraRequired，不丢依赖");
});

// 03-R4：插件视图与功能开放页画的是**同一条依赖边**（电商 Agent 依赖创建台的能力），
// 两处必须同向：前置（基石）在上、被依赖的缩进在下。
// 方向反了管理员就会在两处得到相反的结论（这正是 03-R4 修的缺陷）。
test("插件视图与功能开放的依赖树同向：前置在上、被依赖的缩进在下", async () => {
    const { buildPluginTree, flattenPluginTree } = await import("../src/pages/admin/components/plugin-tree-view.tsx");
    const { DEPLOY_PLUGIN_TREE } = await import("../src/lib/deploy-modules.generated.ts");

    const nodes = DEPLOY_PLUGIN_TREE.nodes.map((node) => ({
        id: node.id,
        kind: node.kind,
        name: node.name,
        capabilities: node.capabilities.map((capability) => ({ id: capability.id, feature: "feature" in capability ? capability.feature : undefined })),
        dependencies: node.dependencies,
    }));

    const { roots, childrenOf } = buildPluginTree(nodes);
    // 根 = 没有前置的那些插件（基石），电商 Agent 有前置所以不是根。
    const rootIds = roots.map((link) => link.node.id);
    assert.ok(!rootIds.includes("ecommerce"), "依赖别人（电商 Agent）不该是根");
    assert.ok(rootIds.includes("workbench"), "不依赖别人的（创建台）应是根");
    // 创建台的子节点 = 依赖它的插件 = 电商 Agent。
    const children = childrenOf.get("workbench") ?? [];
    assert.deepEqual(
        children.map((link) => link.node.id),
        ["ecommerce"],
        "创建台的子节点应是依赖它的电商 Agent",
    );
    // 每个插件只出现一次（树不能把同一节点复制到多个前置下面）。
    const allIds = [...rootIds, ...[...childrenOf.values()].flat().map((link) => link.node.id)];
    assert.equal(new Set(allIds).size, allIds.length, "同一插件不能在依赖树里出现多次");
    assert.equal(allIds.length, nodes.length, "依赖树必须包含全部插件");

    // 展平后（面板一行一节点的读法）方向仍然是「基石在上、应用插件缩进在下」。
    const flat = flattenPluginTree(nodes);
    const depthOf = (id: string) => flat.find((row) => row.node.id === id)?.depth ?? -1;
    assert.ok(depthOf("workbench") < depthOf("ecommerce"), "基石（创建台）应在应用插件（电商 Agent）之上");
    assert.equal(depthOf("workbench"), 0, "基石是根行");
    assert.equal(depthOf("ecommerce"), 1, "应用插件缩进一行");
});
