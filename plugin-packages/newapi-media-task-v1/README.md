# NewAPI Media Task Channel 1

该目录是独立官方协议插件源码。

上游同时返回网关 `content_url` 和原始 CDN 视频地址时，优先下载网关内容地址；保留只有 `video_url` 等旧响应的兼容。下载和保存沿用原任务，不重新提交生成，渠道鉴权只发送给同源网关。

后端从生成的 `newapi-media-task-v1.yingce-plugin` 包加载，不依赖系统内置 `host:` 适配器。

完整接口见 [docs/interface.md](docs/interface.md)。
