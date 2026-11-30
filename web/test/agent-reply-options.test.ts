import { expect, test } from "bun:test";
import { extractAgentReplyOptions } from "@/lib/canvas/agent-reply-options";

test("普通事实编号列表保持正文，不渲染成可点击选项", () => {
    expect(extractAgentReplyOptions("我已经完成了检查，结果如下。\n\n1. 当前使用本地存储\n2. 第 1 集共有 4 个镜头\n3. 还有 2 个待处理任务")).toBeNull();
});

test("明确询问下一步时识别带双空格的编号选项", () => {
    expect(extractAgentReplyOptions("你想先处理哪一项？\n\n1  继续处理\n2  修改方向\n3  检查配置")).toMatchObject({
        body: "你想先处理哪一项？",
        options: [
            { marker: "1", title: "继续处理", text: "继续处理" },
            { marker: "2", title: "修改方向", text: "修改方向" },
            { marker: "3", title: "检查配置", text: "检查配置" },
        ],
    });
});

test("代码块里的编号不识别为回复选项", () => {
    expect(extractAgentReplyOptions("```text\n1. 继续处理\n2. 修改方向\n```")).toBeNull();
});

test("状态编号后面的动作列表单独显示为可点击选项", () => {
    const parsed = extractAgentReplyOptions(
        [
            "两点必须知道的状态",
            "",
            "1. 这一集仍按剧本正文处理",
            "2. 新正文要在后续重新改编时生效",
            "3. 存储公网地址仍未配置",
            "",
            "4. 先恢复制作，让第 2 集按新正文开始改编",
            "5. 先看我下一步准备怎么做：把这段正文拆成 40–45 个镜头",
            "6. 正文还想再调（更冷硬、加对白、缩到 1000 字内）",
        ].join("\n"),
    );
    expect(parsed?.body).toBe("两点必须知道的状态\n\n1. 这一集仍按剧本正文处理\n2. 新正文要在后续重新改编时生效\n3. 存储公网地址仍未配置");
    expect(parsed?.options).toEqual([
        { marker: "1", title: "先恢复制作，让第 2 集按新正文开始改编", text: "先恢复制作，让第 2 集按新正文开始改编" },
        { marker: "2", title: "先看我下一步准备怎么做", detail: "把这段正文拆成 40–45 个镜头", text: "先看我下一步准备怎么做：把这段正文拆成 40–45 个镜头" },
        { marker: "3", title: "正文还想再调（更冷硬、加对白、缩到 1000 字内）", text: "正文还想再调（更冷硬、加对白、缩到 1000 字内）" },
    ]);
});

test("没有编号的连续动作句也能显示为可点击选项", () => {
    expect(extractAgentReplyOptions("当前制作已暂停。\n\n先恢复制作\n先看下一步\n正文还想再调")).toMatchObject({
        body: "当前制作已暂停。",
        options: [{ title: "先恢复制作" }, { title: "先看下一步" }, { title: "正文还想再调" }],
    });
});
