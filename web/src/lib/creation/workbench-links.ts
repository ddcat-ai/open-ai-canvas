// 对应 backend/internal/workbench/seed.go 的内置场景 ID。管理员修改场景名称后，链接仍应指向同一个场景。
const workbenchLinks = new Map<string, string>([
    ["商品作图", "/toolbox/image"],
    ["视频创作", "/toolbox/video"],
    ["换装", "/toolbox/image?tool=14a4559e-6d12-5f0a-a445-80266fd13587"],
    ["换背景", "/toolbox/image?tool=0361faa9-520d-5105-80bd-f029a6d2755e"],
    ["电商详情页", "/toolbox/image?tool=a64bce3c-e1d0-5989-9282-516aa490d60b"],
    ["详情图", "/toolbox/image?tool=50aa009c-55e5-5291-90bb-706bf6b7cb31"],
    ["角色设定", "/toolbox/image?tool=b4f3ffae-7978-5b3b-a2d8-f13740ad2217"],
    ["分镜九宫格", "/toolbox/image?tool=e542f1a6-ca81-5293-be0c-0fbcae8dc21a"],
    ["商品展示", "/toolbox/video?tool=e1f294a0-7092-513f-a605-d6a26987f530"],
    ["穿搭展示", "/toolbox/video?tool=9ee6fd62-7c75-5b07-8a0f-3b562b79bc9b"],
    ["场景空镜", "/toolbox/video?tool=634f8b83-e169-538f-a431-7fc0a019fd3e"],
    ["角色短剧", "/toolbox/video?tool=97abc156-6508-50c0-a03f-1a0db92c601a"],
]);

export function workbenchLink(title: string): string | undefined {
    return workbenchLinks.get(title);
}
