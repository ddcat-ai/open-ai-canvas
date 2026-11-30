export function naonaoVideoSpec({ ref, omit, coalesce, map, filter, eq, gt, lte, len, conditional, sorted, bearer, jsonCreate, asyncResponse }) {
  const images = ref("request.images");
  const videos = ref("request.videos");
  const audios = ref("request.audios");
  const model = ref("request.model");
  const duration = ref("request.output.duration");
  const referenceContent = (kind, media, role) => {
    const type = `${kind}_url`;
    return map(sorted(media), "item", {
      type,
      [type]: { url: ref("item.value") },
      ...(role ? { role } : {})
    });
  };

  return {
    id: "naonao", providerId: "naonao", version: "1.0.0",
    name: "闹闹API", vendor: "闹闹API", capability: "video", auth: bearer,
    description: "通过豆包格式视频接口提交参考图片、音频和视频，轮询并保存成片。",
    readmeIntro: "导入后，在「渠道与模型」填写服务商当前的 API Base URL 和 Key。渠道模型选择「闹闹API」，填写上游模型 ID，按模型实际能力配置素材种类和数量。使用参考素材时，在「支持模式」启用全模态参考，画布选择「全能参考」。",
    params: [
      ["model", "string", true, "model", "模型广场列出的上游模型 ID。"],
      ["prompt", "string", true, "content[].text", "视频提示词。可用 [@图1] 和 [@音频1] 点名对应类型中的第一个素材。"],
      ["images", "media[]", false, "content[].image_url", "参考图片，按顺序提交，最多 10 张。"],
      ["videos", "media[]", false, "content[].video_url", "参考视频，按顺序提交，最多 5 段。"],
      ["audios", "media[]", false, "content[].audio_url", "参考音频，按顺序提交，最多 5 条。"],
      ["duration", "integer", false, "seconds", "成片时长（秒）。"],
      ["aspectRatio", "string", false, "ratio", "成片画幅。"],
      ["resolution", "string", false, "resolution", "成片分辨率。"],
      ["generateAudio", "boolean", false, "generate_audio", "控制成片是否出声。"],
      ["watermark", "boolean", false, "watermark", "控制成片水印，按上游模型支持情况生效。"]
    ],
    videoReferences: { layout: "content", token: "[@图{n}]", dramaTailFrame: "reference-image" },
    validations: [
      { assert: eq(len(filter(images, "item", { $in: [ref("item.role"), ["first_frame", "last_frame"]] })), 0), message: "请使用全能参考模式添加图片。" },
      { assert: lte(len(images), 10), message: "参考图最多 10 张。" },
      { assert: lte(len(audios), 5), message: "参考音频最多 5 条。" },
      { assert: lte(len(videos), 5), message: "参考视频最多 5 段。" }
    ],
    create: jsonCreate("/v1/videos", {
      model,
      content: { $concatArrays: [
        [{ type: "text", text: ref("request.prompt") }],
        referenceContent("image", images, "reference_image"),
        referenceContent("video", videos),
        referenceContent("audio", audios)
      ] },
      ratio: omit(ref("request.output.aspectRatio")),
      seconds: conditional(gt(duration, 0), duration),
      resolution: omit(ref("request.output.resolution")),
      generate_audio: coalesce(ref("request.output.generateAudio"), false),
      watermark: coalesce(ref("request.output.watermark"), false)
    }),
    poll: { method: "GET", path: "/v1/videos/{{taskId}}", intervalSeconds: 5 },
    response: asyncResponse("video", {
      taskId: coalesce(ref("response.id"), ref("response.task_id"), ref("taskId")),
      status: ref("response.status"),
      videos: coalesce(ref("response.url"), ref("response.video_url")),
      message: coalesce(ref("response.error.message"), ref("response.message"))
    }),
    notes: "上游模型 ID 按渠道配置原样发送。按账号开放的规格设置生成参数和报价，在「输入素材」配置各类型的上限。每份素材最大 32 MB，可选公网 URL 或 Data URI。素材编号分别按类型计算。普通参考图以 `image_url` 块提交。轮询完成后用响应的 `url` 或 `video_url` 保存作品。"
  };
}
