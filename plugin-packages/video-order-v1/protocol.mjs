export function videoOrderSpec({ ref, omit, coalesce, map, filter, eq, gt, gte, lte, and, len, trim, conditional, sorted, bearer, jsonCreate }) {
  const model = ref("request.model");
  const prompt = ref("request.prompt");
  const images = ref("request.images");
  const videos = ref("request.videos");
  const audios = ref("request.audios");
  const media = ref("bindings.media");
  const seconds = ref("bindings.seconds");
  const ratio = ref("bindings.ratio");
  const resolution = ref("bindings.resolution");
  const ratios = ["16:9", "9:16", "4:3", "3:4", "1:1"];
  const resolutions = ["480p", "720p"];
  const orderKey = ref("request.extra.idempotencyKey");
  const orderHeaders = { "Idempotency-Key": orderKey };
  const receiptState = ref("response.receipt_state");
  const urls = (items) => omit(map(sorted(items), "item", ref("item.url")));
  const allMatch = (items, condition) => eq(len(filter(items, "item", condition)), len(items));
  const roles = (...values) => ({ $in: [ref("item.role"), values] });
  const matchingUrls = filter(media, "other", eq(ref("other.url"), ref("item.url")));

  return {
    id: "video-order-v1", providerId: "video-order-v1", version: "1.0.1",
    name: "MILI", vendor: "社区", capability: "video",
    auth: bearer, requiresPublicMediaUrls: true, idempotentCreate: true,
    description: "按订单提交视频生成请求，查询回执、跟踪任务并下载成片。",
    readmeIntro: "在渠道连接中填写服务地址和 API Key，渠道模型选择「MILI」，在「上游模型 ID」中填写账户开通的完整型号。该字段区分大小写。支持文生视频与普通图片、视频、音频参考。",
    params: [
      ["model", "string", true, "model", "渠道模型中配置的上游型号，保留大小写。"],
      ["prompt", "string", true, "prompt", "视频提示词，最多 10,000 个字符。"],
      ["duration", "integer", false, "seconds", "4–15 整秒，默认 5 秒。"],
      ["aspectRatio", "string", false, "ratio", "16:9、9:16、4:3、3:4、1:1，默认 16:9。"],
      ["resolution", "string", false, "resolution", "480p 或 720p，默认 480p。"],
      ["images", "media[]", false, "images", "最多 9 张普通参考图，使用免登录的公网 HTTP(S) 文件直链。"],
      ["videos", "media[]", false, "videos", "最多 3 段参考视频，使用免登录的公网 HTTP(S) 文件直链。"],
      ["audios", "media[]", false, "audios", "最多 3 段参考音频，使用免登录的公网 HTTP(S) 文件直链。"]
    ],
    videoReferences: { layout: "images", token: "@图片{n}", dramaTailFrame: "reference-image" },
    requestBindings: [
      { name: "media", value: { $concatArrays: [images, videos, audios] } },
      { name: "seconds", value: coalesce(ref("request.output.duration"), 5) },
      { name: "ratio", value: coalesce(ref("request.output.aspectRatio"), "16:9") },
      { name: "resolution", value: coalesce(ref("request.output.resolution"), "480p") }
    ],
    validations: [
      { assert: gt(len(trim(model)), 0), message: "请填写上游模型 ID" },
      { assert: and(gt(len(trim(prompt)), 0), lte(len(prompt), 10000)), message: "视频提示词须为 1–10000 个字符" },
      { assert: gt(len(trim(orderKey)), 0), message: "缺少已保存的订单幂等键" },
      { assert: and(gte(seconds, 4), lte(seconds, 15)), message: "视频时长须为 4–15 整秒" },
      { assert: { $in: [ratio, ratios] }, message: "画幅须为 16:9、9:16、4:3、3:4 或 1:1" },
      { assert: { $in: [resolution, resolutions] }, message: "分辨率须为 480p 或 720p" },
      { assert: { $in: [ref("request.operation"), ["", "text_to_video", "reference_to_video", "audio_to_video"]] }, message: "请选择文生视频或普通素材参考模式，首尾帧模式不可用" },
      { assert: lte(len(images), 9), message: "最多可添加 9 张参考图" },
      { assert: lte(len(videos), 3), message: "最多可添加 3 段参考视频" },
      { assert: lte(len(audios), 3), message: "最多可添加 3 段参考音频" },
      { assert: allMatch(images, roles("", "reference_image")), message: "请使用普通参考图，移除首帧、尾帧等专用角色" },
      { assert: allMatch(videos, roles("", "reference_video")), message: "请使用普通参考视频" },
      { assert: allMatch(audios, roles("", "reference_audio", "reference_voice")), message: "请使用普通参考音频" },
      { assert: allMatch(media, { $publicMediaUrl: ref("item.url") }), message: "参考素材须使用免登录的公网 HTTP(S) 文件直链" },
      { assert: allMatch(media, eq(len(matchingUrls), 1)), message: "同一素材只可提交一次，请移除重复的参考直链" }
    ],
    create: jsonCreate("/v1/videos", {
      model, prompt, seconds, ratio, resolution,
      images: urls(images), videos: urls(videos), audios: urls(audios)
    }, { headers: orderHeaders }),
    receipt: {
      method: "GET", path: "/v1/video-receipts", headers: orderHeaders,
      taskId: ref("response.id"), state: conditional({ $in: [receiptState, ["admitted", "done"]] }, "accepted", receiptState),
      pendingConflictCode: "idempotency_in_progress", retryAfterNotFound: true
    },
    poll: { method: "GET", path: "/v1/videos/{{taskId}}" },
    result: { method: "GET", path: "/v1/videos/{{taskId}}/content", headers: { Accept: "video/mp4" } },
    response: {
      taskId: ref("response.id"), status: ref("response.status"),
      message: ref("response.error.message"), errorPaths: ["error.message"]
    },
    notes: [
      "素材按类型和顺序进入对应数组，每个文件只提交一次。提示词可以用 `@图片1`、`@视频1`、`@音频1` 引用每类第一个素材。单独的音频也可作为参考。素材直链支持 HTTP 或 HTTPS，须允许从公网免登录读取。请在渠道中按规格配置每条视频的报价。",
      "首次提交前保存该订单唯一的 `Idempotency-Key`。未收到任务编号时，用原 API Key 和订单键查询 `GET /v1/video-receipts`。`receipt_state` 为 `admitted` 或 `done` 时，取 `id` 继续查原任务。`processing` 时继续查询同一回执，`rejected` 表示订单未受理。回执首次返回 `404` 时稍后再查一次，仍未找到时，使用原键和完全相同的请求参数重新提交。",
      "取得 `id` 后，用同一 API Key 查询原任务。`queued`、`in_progress` 表示仍在处理，轮询超时后可继续查询。`failed` 时查看 `error.message` 并保留任务编号。`completed` 后从原 `/content` 入口下载。遇到 `503` 或上游仍在保存成片时，遵守 `Retry-After` 再访问原下载入口。签名地址过期时也从此入口重新获取。"
    ].join("\n\n")
  };
}
