export function manchuangSeedanceSpec({ ref, omit, coalesce, map, filter, eq, ne, gt, lte, and, len, trim, sorted, conditional, bearer, jsonCreate, asyncResponse }) {
  const fast = "seedance2.0-fast（db渠道）";
  const mini = "seedance2.0-mini（极速特价）";
  const ratios = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
  const output = { resolutions: ["720p"], minSeconds: 15, maxSeconds: 15, generateAudio: false };
  const modes = (inputRoles) => ({
    text_to_video: { maxImages: 0, inputRoles: [], ratios },
    reference_to_video: { maxImages: 9, inputRoles, ratios }
  });

  const images = ref("request.images");
  const videos = ref("request.videos");
  const audios = ref("request.audios");
  const media = { $concatArrays: [images, videos, audios] };
  const durationMs = ref("item.metadata.durationMs");
  const knownVideoDurations = map(filter(videos, "item", gt(durationMs, 0)), "item", durationMs);
  const urls = (items) => omit(map(sorted(items), "item", ref("item.url")));
  const allMatch = (items, condition) => eq(len(filter(items, "item", condition)), len(items));
  const roleIn = (...roles) => ({ $in: [ref("item.role"), roles] });
  const isMini = eq(ref("request.model"), mini);

  return {
    id: "manchuang-seedance", providerId: "manchuang-seedance", version: "1.0.0",
    name: "漫创 Seedance", vendor: "漫创 AI", capability: "video",
    baseUrl: "https://api.manchuangai.com", auth: bearer, requiresPublicMediaUrls: true,
    description: "漫创 Seedance 2.0 Fast（db渠道）与 Mini（极速特价）视频生成。",
    readmeIntro: `请使用支持 \`metadata-reference-images\` 参考图布局和 \`poll.intervalSeconds\` 的影策后端。在漫创渠道的模型设置中，将 \`${fast}\` 和 \`${mini}\` 分别绑定到本插件并应用对应型号的能力预设。两款都生成 15 秒、720p 视频。项目画幅写入 \`metadata.ratio\`。`,
    params: [
      ["model", "string", true, "model", `${fast} 或 ${mini}。`],
      ["prompt", "string", true, "prompt", "视频提示词。Mini 最多 10000 字。"],
      ["aspectRatio", "string", false, "metadata.ratio", `可选 ${ratios.join("、")}，省略时使用 16:9。`],
      ["duration", "integer", false, "metadata.duration", "固定 15 秒。"],
      ["resolution", "string", false, "metadata.resolution", "固定 720p。"],
      ["images", "media[]", false, "metadata.referenceImages", "最多 9 张普通参考图，按顺序编号。"],
      ["videos", "media[]", false, "metadata.referenceVideos", "仅 Mini，最多 3 段，合计不超过 15 秒。"],
      ["audios", "media[]", false, "metadata.referenceAudios", "仅 Mini，最多 3 段，须搭配参考图或参考视频。"]
    ],
    videoReferences: { layout: "metadata-reference-images", token: "参考图{n}", dramaTailFrame: "reference-image" },
    videoModes: {
      [fast]: modes(["reference_image"]),
      [mini]: modes(["reference_image", "reference_video", "reference_audio"])
    },
    videoOutputs: { [fast]: output, [mini]: output },
    requestBindings: [{ name: "operation", value: conditional(gt(len(media), 0), "reference_to_video", "text_to_video") }],
    validations: [
      { assert: gt(len(trim(ref("request.prompt"))), 0), message: "请填写漫创 Seedance 视频提示词" },
      { assert: { $or: [{ $not: isMini }, lte(len(ref("request.prompt")), 10000)] }, message: "漫创 Mini 提示词最多 10000 字" },
      { assert: { $or: [ne(ref("request.operation"), "text_to_video"), eq(len(media), 0)] }, message: "携带参考素材时请选择参考生视频" },
      { assert: { $or: [ne(ref("request.operation"), "reference_to_video"), gt(len(media), 0)] }, message: "漫创参考生视频至少需要一项参考素材" },
      { assert: { $or: [isMini, and(eq(len(videos), 0), eq(len(audios), 0))] }, message: "漫创 Fast DB 只接受参考图片" },
      { assert: allMatch(images, roleIn("", "reference_image")), message: "漫创 Seedance 只接受普通参考图，请移除首尾帧或其他图片角色" },
      { assert: allMatch(videos, roleIn("", "reference_video")), message: "漫创 Mini 只接受普通参考视频" },
      { assert: allMatch(audios, roleIn("", "reference_audio", "reference_voice")), message: "漫创 Mini 只接受参考音频" },
      { assert: allMatch(media, { $publicHttpsUrl: ref("item.url") }), message: "漫创参考素材须使用公网 HTTPS 文件直链" },
      { assert: lte(len(videos), 3), message: "漫创 Mini 最多接受 3 段参考视频" },
      { assert: lte({ $sum: knownVideoDurations }, 15000), message: "漫创 Mini 参考视频合计时长不能超过 15 秒" },
      { assert: lte(len(audios), 3), message: "漫创 Mini 最多接受 3 段参考音频" },
      { assert: { $or: [eq(len(audios), 0), gt(len(images), 0), gt(len(videos), 0)] }, message: "漫创 Mini 的参考音频须搭配参考图或参考视频" }
    ],
    create: jsonCreate("/v1/videos", {
      model: ref("request.model"), prompt: ref("request.prompt"),
      metadata: {
        duration: 15, ratio: coalesce(ref("request.output.aspectRatio"), "16:9"), resolution: "720p",
        referenceImages: urls(images), referenceVideos: urls(videos), referenceAudios: urls(audios)
      }
    }),
    poll: { method: "GET", path: "/v1/videos/{{taskId}}", intervalSeconds: 5 },
    response: asyncResponse("video", {
      taskId: coalesce(ref("response.id"), ref("response.task_id"), ref("taskId")),
      status: ref("response.status"), videos: ref("response.metadata.url"),
      message: ref("response.error.message"), errorPaths: ["error.code", "error.message"]
    }),
    notes: "Fast DB 支持文生与参考图生成。Mini 另支持参考视频和带视觉参考的音频。宿主校验已知的参考视频时长，只有直链且缺少时长信息时，由漫创核验实际总长。参考素材通过公网 HTTPS 文件直链发送。短剧续接时，上一段尾帧占一个普通参考图名额。宿主用创建回执中的任务号和同一渠道凭据每 5 秒查询一次，取得结果后保存视频。[漫创模型接口文档](https://api.manchuangai.com/docs/)"
  };
}
