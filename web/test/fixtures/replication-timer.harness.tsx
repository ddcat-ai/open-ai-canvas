import { afterAll, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import { renderToStaticMarkup } from "react-dom/server";
import { generationStartedAt, rememberGenerationStart } from "@/pages/ecommerce/video/replication-attempt";

const dom = new Window({ url: "https://timer.invalid/shop/video" });
const previous = Object.getOwnPropertyDescriptor(globalThis, "window");
Object.defineProperty(globalThis, "window", { value: dom, configurable: true });
afterAll(() => {
    mock.restore();
    if (previous) Object.defineProperty(globalThis, "window", previous);
    else Reflect.deleteProperty(globalThis, "window");
    dom.happyDOM.abort();
});
const t = (key: string, data: any = {}) => key.endsWith(".elapsed") ? data.elapsed : key;
mock.module("react-i18next", () => ({ useTranslation: () => ({ t }) }));
mock.module("@/i18n", () => ({ currentLocale: () => "zh-CN", translate: t }));
mock.module("@/pages/shop/shop-thinking", () => ({ ShopOrb: () => null }));
mock.module("antd", () => ({
    Button: ({ children, ...props }: any) => <button aria-label={props["aria-label"]}>{children}</button>,
    Dropdown: ({ children, menu }: any) => <div data-choices={menu.items.map((item:any) => item.key).join(",")}>{children}</div>,
    Input: {},
}));
mock.module("@/components/video-preview-dialog", () => ({ VideoPreviewDialog: () => null }));
mock.module("@/components/video-player", () => ({ VideoPlayer: () => null }));
mock.module("@/components/ui/product/app-modal", () => ({ AppModal: () => null }));
mock.module("@/services/api/resources", () => ({ resourceFileUrl: (id: string) => id }));
mock.module("@/services/api/video-replication", () => ({ downloadVideoReplicationComparison: mock() }));
mock.module("@/services/browser-download", () => ({ downloadBrowserMedia: mock(), resolveBrowserMediaDownloadHref: mock() }));
mock.module("@/pages/ecommerce/video/publish-video-dialog", () => ({ PublishVideoDialog: () => null }));
mock.module("@/pages/ecommerce/video/replication-output-review", () => ({ ReplicationOutputReview: () => null }));
mock.module("@/pages/ecommerce/video/use-ecommerce-video", () => ({
    isActiveProject: (project: any) => project.status === "generating", canCancelVideoGeneration: () => false,
    isVideoGenerationStopped: () => false, VIDEO_SUBMITTING_STAGE:"正在提交生成任务",
}));
const { EcommerceVideoResults } = await import("@/pages/ecommerce/video/video-results");
const now = Date.now();
const iso = (delta: number) => new Date(now - delta).toISOString();
const p: any = {
    id: "same", status: "generating", stage: "生成中", title: "复刻", videoType:"product",
    parameters: { auto: true, submissionId: "retry-2", replaceMode: "product", maxVideoTasks: 1 },
    runs: [], outputs: [], assets:[{category:"reference_video",isPrimary:true,resourceId:"original"}],
    createdAt:iso(153*60000), updatedAt:iso(2200), analysis:{analyzedAt:iso(150*60000)},
    plan: { confirmedAt: iso(4500), segments:[{shotId:"s1"}] },
};
const render = (project: any, gallery = false) => renderToStaticMarkup(<EcommerceVideoResults replicationHistory gallery={gallery} state={{ projects: [project] } as any} />);
test("retry uses this submission through analysis, rendering and reload", () => {
    rememberGenerationStart({...p, parameters:{submissionId:"retry-1"}}, now - 153*60000);
    expect(generationStartedAt(p,now)).toBe(now - 4500);
    rememberGenerationStart(p,now-6000);
    expect(generationStartedAt(p,now)).toBe(now-6000);
    expect(generationStartedAt({...p,status:"composing"},now+10000)).toBe(now-6000);
    expect(generationStartedAt({...p,status:"analyzing",analysisStartedAt:iso(7100)},now)).toBe(now-7100);
    expect(generationStartedAt({...p,plan:undefined,parameters:{submissionId:"new"}},now)).toBe(now-2200);
    const html=render(p);
    expect(html).toContain("生成完整视频");
    expect(html).not.toContain("hintGenerate");
    expect(html).not.toContain(".hours");
    expect(render({...p,plan:{segments:[{shotId:"a"},{shotId:"b"}]}})).toContain("hintGenerate");
});
test("rejected and unverified renders have an unobstructed preview and allow review and download only", () => {
    const out={id:"o",status:"quality_failed",createdAt:iso(500),resourceId:"new",quality:{passed:false,checks:[]}};
    const rejected={...p,status:"failed",stage:"成片质量检查未通过",outputs:[out]};
    const unverified={...p,status:"completed",outputs:[{...out,status:"succeeded",quality:{passed:true,checks:[]}}]};
    for (const project of [rejected, unverified]) {
        for (const gallery of [true, false]) {
            const html = render(project, gallery);
            expect(html).toContain("ecv-result is-failed");
            expect(html).toContain("ecv-result-poster");
            expect(html).not.toContain("ecv-result-banner");
            expect(html).not.toContain("成片复核未通过");
            expect(html).not.toContain("可核对画面或下载样片");
            expect(html).not.toContain("替换效果待核实");
            expect(html).toContain("核对替换效果");
            expect(html).toContain("video,comparison");
            expect(html).not.toContain("上传作品");
            expect(html).not.toContain(",publish");
        }
    }
    for(const item of [{...rejected,stage:"分析失败",error:"本轮分析失败"},{...rejected,outputs:[{...out,createdAt:iso(120000)}],error:"本轮分析失败"}]){
        const next=render(item);
        expect(next).toContain("ecv-result-banner is-failed");
        expect(next).toContain("本轮分析失败");
        expect(next).not.toContain("成片复核未通过");
        expect(next).not.toContain("video,comparison");
    }
});
test("verified current outputs retain both publishing paths", () => {
    const output = { id: "o", status: "succeeded", createdAt: iso(500), resourceId: "new", quality: { passed: true, checks: [{ name: "商品替换复核", status: "pass" }] } };
    const verified = { ...p, status: "completed", outputs: [output] };
    expect(render(verified)).toContain("ecv-result is-done");
    expect(render(verified)).toContain("上传作品");
    expect(render(verified, true)).toContain(",publish");
});
