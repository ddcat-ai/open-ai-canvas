export function dashscopeHappywanVideoSpec({ ref, omit, coalesce, map, filter, eq, ne, gt, gte, lte, and, len, trim, lower, at, conditional, sorted, bearer, jsonCreate, asyncResponse }) {
  const id = "dashscope-happywan-video";
  const models = ["happywan", "happywan-prime", "happywan-prime-us"];
  const request = (path) => ref(`request.${path}`);
  const option = (name) => ref(`request.providerOptions.${id}.${name}`);
  const inputs = request("inputs");
  const operation = request("operation");
  const taskType = lower(trim(coalesce(option("reference_task_type"), "")));
  const ratio = trim(request("aspectRatio"));
  const duration = request("duration");
  const outputFormat = lower(trim(coalesce(option("output_format"), "")));
  const prompt = trim(request("prompt"));

  // 百炼把首尾帧与参考素材分成两套互斥语义；未指定角色的图片默认按普通参考图处理，
  // 不能把同一张图既当首帧又当参考图发送。
  const mediaType = coalesce(
    conditional({ $in: [ref("media.role"), ["subject_reference", "style_reference"]] }, "reference_image", conditional(
      eq(ref("media.role"), "reference_voice"), "reference_audio", ref("media.role")
    )),
    conditional(eq(ref("media.kind"), "image"), "reference_image", conditional(
      eq(ref("media.kind"), "video"), "reference_video", conditional(
        eq(ref("media.kind"), "audio"), "reference_audio", ref("media.kind")
      )
    ))
  );
  const count = (type) => len(filter(inputs, "media", eq(mediaType, type)));
  const frames = len(filter(inputs, "media", { $in: [mediaType, ["first_frame", "last_frame"]] }));
  const references = ({ $add: [count("reference_image"), count("reference_video"), count("reference_audio")] });
  const durationMs = (kind) => ({ $sum: map(filter(inputs, "media", eq(ref("media.kind"), kind)), "media", ref("media.metadata.durationMs")) });
  const onlyMediaType = (type) => eq(count(type), len(inputs));
  const ratioAdaptive = { $in: [ratio, ["", "adaptive"]] };
  const smartDuration = { $in: [duration, [0, -1]] };
  const checked = (assert, message) => ({ assert, message: `HappyWan · ${message}` });

  return {
    id, providerId: id, version: "1.0.0",
    name: "DashScope HappyWan Video", vendor: "Alibaba Cloud", capability: "video",
    baseUrl: "", auth: bearer, requiresPublicMediaUrls: true,
    description: "通过阿里云百炼 HappyWan 全能参考视频接口生成视频。渠道 Base URL 必须是模型所在地域的业务空间专属 Endpoint。",
    readmeIntro: "在渠道里选择「DashScope HappyWan Video」，Base URL 填写 `https://{WorkspaceId}.{region}.maas.aliyuncs.com`，API Key、模型和地域必须一致。按账号开放情况填写上游模型 ID（`happywan`、`happywan-prime` 或 `happywan-prime-us`），再配置时长、分辨率、画幅和价格。",
    videoReferences: { layout: "input-media", token: "参考图{n}", dramaTailFrame: "reference-image" },
    params: [
      ["model", "string", true, "model", "上游模型 ID，支持 happywan、happywan-prime 或 happywan-prime-us。"],
      ["prompt", "string", false, "input.prompt", "视频提示词，最多 25000 字符；与素材至少提供一项。"],
      ["images", "media[]", false, "input.media[].type=first_frame/last_frame/reference_image", "首帧、尾帧或参考图片，显式 role 决定类型。"],
      ["videos", "media[]", false, "input.media[].type=reference_video", "参考视频。"],
      ["audios", "media[]", false, "input.media[].type=reference_audio", "参考音频。"],
      ["duration", "integer", false, "parameters.duration", "输出时长秒数；不传使用智能时长 -1，传值时范围 2～45。"],
      ["aspectRatio", "string", false, "parameters.ratio", "画幅比例，默认 adaptive。"],
      ["resolution", "string", false, "parameters.resolution", "分辨率档位，默认 1080P。"],
      ["generateAudio", "boolean", false, "parameters.audio", "是否生成输出声轨；参考音频是输入素材，与开关无关。"],
      ["watermark", "boolean", false, "parameters.watermark", "水印开关，默认关闭。"],
      ["providerOptions", "object", false, "provider-specific fields", "插件命名空间内的厂商扩展字段。"]
    ],
    validations: [
      checked({ $in: [trim(request("model")), models] }, "仅支持 happywan、happywan-prime 或 happywan-prime-us"),
      checked({ $or: [gt(len(prompt), 0), gt(len(inputs), 0)] }, "需要提示词或输入素材"),
      checked(lte(len(prompt), 25000), "提示词不能超过 25000 字符"),
      checked({ $in: [lower(trim(request("resolution"))), ["", "480p", "720p", "1080p"]] }, "resolution 仅支持 480P、720P、1080P"),
      checked({ $in: [ratio, ["", "adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"]] }, "不支持该画幅比例"),
      checked({ $or: [smartDuration, and(gte(duration, 2), lte(duration, 45))] }, "输出时长须为 2～45 秒，或使用智能时长 -1"),
      checked(lte(count("first_frame"), 1), "最多一个首帧"),
      checked(lte(count("last_frame"), 1), "最多一个尾帧"),
      checked({ $or: [eq(frames, 0), eq(frames, len(inputs))] }, "首帧、尾帧不能与参考图片、参考视频或参考音频混用"),
      checked(lte(count("reference_image"), 50), "参考图片上限为 50 张"),
      checked(lte(count("reference_video"), 10), "参考视频上限为 10 段"),
      checked(lte(count("reference_audio"), 10), "参考音频上限为 10 段"),
      checked(lte(durationMs("video"), 45000), "参考视频总时长不能超过 45 秒"),
      checked(lte(durationMs("audio"), 45000), "参考音频总时长不能超过 45 秒"),
      checked(eq(len(inputs), len(filter(inputs, "media", { $in: [mediaType, ["first_frame", "last_frame", "reference_image", "reference_video", "reference_audio"]] }))), "存在不支持的输入角色"),
      ...[
        ["image", ["first_frame", "last_frame", "reference_image"]],
        ["video", ["reference_video"]],
        ["audio", ["reference_audio"]]
      ].map(([kind, roles]) => checked(eq(len(filter(inputs, "media", and(eq(ref("media.kind"), kind), { $not: { $in: [mediaType, roles] } }))), 0), `${kind} 素材与所选角色不匹配`)),
      checked({ $in: [taskType, ["", "auto", "reference", "edit", "extend"]] }, "reference_task_type 仅支持 auto、reference、edit 或 extend"),
      checked({ $or: [ne(taskType, "reference"), gt(references, 0)] }, "参考生视频任务需要至少一项参考素材"),
      checked({ $or: [ne(taskType, "edit"), and(gt(count("reference_video"), 0), ratioAdaptive, smartDuration)] }, "编辑任务必须包含参考视频，ratio 必须为 adaptive，duration 必须为 -1"),
      checked({ $or: [ne(taskType, "extend"), and(gt(len(inputs), 0), onlyMediaType("reference_video"), ratioAdaptive)] }, "延长任务只接受参考视频，ratio 必须为 adaptive"),
      checked({ $in: [outputFormat, ["", "mp4", "mov"]] }, "output_format 仅支持 mp4 或 mov")
    ],
    create: jsonCreate("/api/v1/services/aigc/video-generation/video-synthesis", {
      model: ref("request.model"),
      input: {
        prompt: omit(ref("request.prompt")),
        media: omit(map(sorted(inputs), "media", { type: mediaType, url: ref("media.value") }))
      },
      parameters: {
        reference_task_type: omit(taskType),
        resolution: omit({ $upper: ref("request.resolution") }),
        ratio: omit(ratio),
        duration: omit(conditional(eq(duration, 0), null, duration)),
        audio: coalesce(option("audio"), ref("request.generateAudio")),
        return_last_frame: omit(option("return_last_frame")),
        output_format: omit(outputFormat),
        watermark: ref("request.watermark")
      }
    }, { headers: { "X-DashScope-Async": "enable" }, originPath: true }),
    poll: { method: "GET", path: "/api/v1/tasks/{{taskId}}", intervalSeconds: 15, originPath: true },
    response: asyncResponse("video", {
      taskId: coalesce(ref("response.output.task_id"), ref("taskId")),
      status: conditional(eq(lower(ref("response.output.task_status")), "unknown"), "failed", ref("response.output.task_status")),
      message: coalesce(
        ref("response.error.message"),
        ref("response.message"),
        ref("response.output.message"),
        conditional(eq(lower(ref("response.output.task_status")), "unknown"), "HappyWan 任务不存在或已超过 24 小时查询有效期")
      ),
      videos: ref("response.output.video_url"),
      usage: ref("response.usage"),
      errorPaths: ["code", "output.code"],
      messagePaths: ["message", "output.message"],
      resultEphemeral: true
    }),
    notes: "渠道 Base URL 必须填写已开通地域的业务空间专属 Endpoint，例如 `https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com`；模型、Endpoint 和 API Key 必须同地域，公共 dashscope.aliyuncs.com 不可用。\n\n首帧、尾帧各最多 1 张，且与参考图片/视频/音频互斥；参考图片最多 50 张，参考视频和音频各最多 10 段、各自总时长不超过 45 秒。提示词最多 25000 字符，超出由上游截断。\n\n`providerOptions.dashscope-happywan-video.reference_task_type` 可显式选择 auto/reference/edit/extend。编辑必须包含参考视频、ratio=adaptive、duration=-1；延长只接受参考视频且 ratio=adaptive；文生视频和图生视频保持 auto。`return_last_frame` 只在上游返回 `output.last_frame_url` 时产生额外静帧，不改变视频结果。\n\n任务状态 UNKNOWN 终止为失败并提示 24 小时查询有效期；结果 URL 同样只有 24 小时，宿主持久化临时媒体。usage 保留输出时长、输入视频时长、fps、SR 和 ratio，不直接改写本地计费规则。\n\n官方接口：[HappyWan 视频生成 API](https://help.aliyun.com/zh/model-studio/happywan-video-generation-api-reference)。"
  };
}
