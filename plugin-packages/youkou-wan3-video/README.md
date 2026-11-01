# Youkou 阿里云 Wan 3.0 视频

Youkou API 的 `阿里云 Wan 3.0` 视频生成协议插件。插件使用平台公布的异步任务接口：

```text
POST /v1/videos
GET  /v1/tasks/{task_id}
GET  /v1/tasks/{task_id}/content
POST /v1/media/uploads
```

## 安装

将 `youkou-wan3-video.yingce-plugin` 上传到「管理后台 → 插件」，或放入源码的 `plugin-packages/` 后重新打包后端。

安装后新增一个视频渠道：

```text
Base URL：https://api.youkou.cc/v1
API Key：      Youkou 控制台创建的 Key
模型 ID：      阿里云 Wan 3.0
协议：         youkou-wan3-video
```

插件路径已经包含 `/v1` 之后的 `/videos`、`/tasks`、`/media/uploads`，所以 Base URL 必须保留 `/v1`，不要填成 `https://api.youkou.cc`，否则请求会落到错误路径。

## 支持

- `prompt`：必填；
- `model`：固定 `阿里云 Wan 3.0`，不能替换成展示名或 `public_model_id`；
- 参考图片/视频/音频：最多 10/5/5 个，混合总数最多 20；
- 时长：2–30 秒，未设置时省略；
- 分辨率：`480P`、`720P`、`1080P`；界面传入小写时会自动转成上游要求的的大写；
- 画面比例：`adaptive`、`16:9`、`4:3`、`1:1`、`3:4`、`9:16`；
- 参考素材先上传，拿到 `media_id` 后再提交生成；
- 创建返回 HTTP 202 原任务，插件保存任务 ID，轮询原任务，完成后读取 `/content` 下载视频。

## 明确不支持

- `frame_rate`；
- `video_reference_frame_mode`；
- `generation_options`；
- 取消任务（平台合同未公布取消接口）；
- 外部 URL、路径或 Base64 作为参考素材（只接受先上传得到的 `media_id`）；
- 一次生成多条视频（当前模型合同只描述单任务结果）。

## 价格

插件不猜测价格。`GET /pricing` 中的价格和 `pricing.status=unknown` 必须在后台单独确认；没有价格不等于免费。

## 接入前核验

当前 SDK/目录合同来自调用方提供的接口说明，尚未用真实 Key 调用 `GET /models` 验证。安装前请先用真实 Key 核验：

```text
GET https://api.youkou.cc/v1/models
```

确认返回的 `id`、`output_type=video`、`endpoints=["/v1/videos"]` 与本插件一致；缺失、权限不足或字段不一致时应停止，不猜测、不换模型。
