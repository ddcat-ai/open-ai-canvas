# Codex 任务：影策 Canvas 近两天 PR 评审

项目：影策（infinite-canvas），仓库 ddcat-ai/open-ai-canvas，本地目录 /Users/catdd/Desktop/work/infinite-canvas，主分支 main。
今天是 2026-12-05，北京时间 08:50。

任务：只做评审和分析，禁止合并、禁止关闭 PR、禁止修改任何代码文件、禁止 push。只允许写一个报告文件。

步骤：
1. 用 curl 访问 GitHub API，列出仓库 ddcat-ai/open-ai-canvas 最近两天（2026-12-03 至 2026-12-05）新建或有更新的 PR，包括 open、closed、merged 状态。API：https://api.github.com/repos/ddcat-ai/open-ai-canvas/pulls?state=all&sort=updated&direction=desc&per_page=30 。注意不要用 gh，机器上没有 gh。
2. 对每个符合时间的 PR，用 git fetch origin pull/<编号>/head 拿到分支，或用 curl 取 PR diff / files，实际看改了哪些文件、改了什么，不要只看标题猜。
3. 结合本地 main 分支和项目定位（影策是 AI 影视与短剧创作工作台：小说改编、拆集、角色、分镜、视频生成、成片、无限画布）判断每个 PR 对产品的实际价值。
4. 把结果写成中文报告，保存到 /Users/catdd/Desktop/work/infinite-canvas/PR-REVIEW-2026-12-05.md，覆盖写这个文件。

报告必须包含：
- 一、PR 总览列表：编号、标题、作者、创建时间、更新时间、状态（open/closed/merged）、改动文件数、核心改动一句话。
- 二、可以合并的 PR：逐个给理由，说明对产品有什么帮助，有没有风险、需不需要先跑测试。
- 三、需要修改后再合并的 PR：逐个说明要改什么。
- 四、不建议合并的 PR（对产品没有帮助、纯属垃圾、重复、方向错误、风险大于收益）：逐个给明确理由，不要含糊，不要说“可合可不合”。
- 五、总体结论：按优先级排序的合并建议顺序。

要求：结论要直接、明确，每个 PR 必须归到上面二、三、四中的一类，不许两边都说。引用 PR 编号、文件路径和关键改动作为证据。
