export function manchuangSeedanceSpec({ ref, omit, coalesce, map, filter, eq, gt, len, trim, sorted, bearer, jsonCreate, asyncResponse }) {
  const images = ref("request.images");
  const videos = ref("request.videos");
  const audios = ref("request.audios");
  const media = { $concatArrays: [images, videos, audios] };
  const urls = (items) => omit(map(sorted(items), "item", ref("item.url")));
  const output = (field) => omit(ref(`request.output.${field}`));
  const allMatch = (items, condition) => eq(len(filter(items, "item", condition)), len(items));
  const roles = (...allowed) => ({ $in: [ref("item.role"), allowed] });

  return {
    id: "manchuang-seedance", providerId: "manchuang-seedance", version: "1.1.0",
    name: "漫创 Seedance", vendor: "漫创 AI", capability: "video",
    baseUrl: "https://api.manchuangai.com", auth: bearer, requiresPublicMediaUrls: true,
    description: "通过漫创视频接口生成视频。模型 ID 和输出规格由渠道管理员配置。",
    readmeIntro: "在渠道里选择「漫创 Seedance」，在「上游模型 ID」填写供应商提供的完整名称。按该型号实际支持的能力填写时长、画幅、分辨率和参考素材，再配置价格。后续增加型号或上游调整规格时，可直接编辑渠道模型。",
    params: [
      ["model", "string", true, "model", "渠道中手填的上游模型 ID，按原值发送。"],
      ["prompt", "string", true, "prompt", "视频提示词。"],
      ["aspectRatio", "string", false, "metadata.ratio", "本次生成的画幅。"],
      ["duration", "integer", false, "metadata.duration", "本次生成的时长（秒）。"],
      ["resolution", "string", false, "metadata.resolution", "本次生成的分辨率。"],
      ["images", "media[]", false, "metadata.referenceImages", "参考图片直链，按顺序编号。"],
      ["videos", "media[]", false, "metadata.referenceVideos", "参考视频直链，按顺序发送。"],
      ["audios", "media[]", false, "metadata.referenceAudios", "参考音频直链，按顺序发送。"]
    ],
    videoReferences: { layout: "metadata-reference-images", token: "参考图{n}", dramaTailFrame: "reference-image" },
    validations: [
      { assert: gt(len(trim(ref("request.model"))), 0), message: "请填写上游模型 ID" },
      { assert: gt(len(trim(ref("request.prompt"))), 0), message: "请填写漫创 Seedance 视频提示词" },
      { assert: allMatch(images, roles("", "reference_image")), message: "漫创参考图字段只接受普通参考图，无法指定首帧或尾帧" },
      { assert: allMatch(videos, roles("", "reference_video")), message: "请使用参考视频角色" },
      { assert: allMatch(audios, roles("", "reference_audio", "reference_voice")), message: "请使用参考音频角色" },
      { assert: allMatch(media, { $publicHttpsUrl: ref("item.url") }), message: "漫创参考素材须使用公网 HTTPS 文件直链" }
    ],
    create: jsonCreate("/v1/videos", {
      model: ref("request.model"), prompt: ref("request.prompt"),
      metadata: {
        duration: output("duration"), ratio: output("aspectRatio"), resolution: output("resolution"),
        referenceImages: urls(images), referenceVideos: urls(videos), referenceAudios: urls(audios)
      }
    }),
    poll: { method: "GET", path: "/v1/videos/{{taskId}}", intervalSeconds: 5 },
    response: asyncResponse("video", {
      taskId: coalesce(ref("response.id"), ref("response.task_id"), ref("taskId")),
      status: ref("response.status"), videos: ref("response.metadata.url"),
      message: ref("response.error.message"), errorPaths: ["error.code", "error.message"]
    }),
    notes: "时长、画幅和分辨率取自本次生成请求，缺省字段交给上游处理。参考素材按顺序发为公网 HTTPS 文件直链。短剧续接把上一段尾帧作为一张参考图。宿主使用创建回执中的任务号每 5 秒查询一次，取得结果后保存视频。[漫创模型接口文档](https://api.manchuangai.com/docs/)"
  };
}
