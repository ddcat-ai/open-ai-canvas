export function seedanceV2GatewaySpec({
  ref,
  omit,
  coalesce,
  map,
  filter,
  eq,
  gt,
  gte,
  lte,
  and,
  len,
  trim,
  lower,
  conditional,
  sorted,
  bearer,
  jsonCreate,
}) {
  const id = "seedance-v2-gateway";
  const option = (name) => ref(`request.providerOptions.${id}.${name}`);
  const images = ref("request.images");
  const videos = ref("request.videos");
  const audios = ref("request.audios");
  const model = ref("request.model");
  const isSeedance25 = eq(model, "doubao-seedance-2-5-260628-max");
  const frameImages = filter(sorted(images), "media", {
    $in: [ref("media.role"), ["first_frame", "last_frame"]],
  });
  const firstFrames = filter(sorted(images), "media", eq(ref("media.role"), "first_frame"));
  const lastFrames = filter(sorted(images), "media", eq(ref("media.role"), "last_frame"));
  const referenceImages = filter(sorted(images), "media", eq(coalesce(ref("media.role"), "reference_image"), "reference_image"));
  const hasFrames = gt(len(frameImages), 0);
  const imageRolesAllowed = eq(
    len(filter(sorted(images), "media", {
      $in: [coalesce(ref("media.role"), "reference_image"), ["reference_image", "first_frame", "last_frame"]],
    })),
    len(images),
  );
  const videoRolesAllowed = eq(
    len(filter(sorted(videos), "media", {
      $in: [coalesce(ref("media.role"), "reference_video"), ["reference_video"]],
    })),
    len(videos),
  );
  const audioRolesAllowed = eq(
    len(filter(sorted(audios), "media", {
      $in: [coalesce(ref("media.role"), "reference_audio"), ["reference_audio", "reference_voice"]],
    })),
    len(audios),
  );
  const draftTaskId = option("draft_task_id");
  const hasDraftTask = gt(len(trim(draftTaskId)), 0);
  const taskType = coalesce(option("omni_reference_task_type"), "auto");
  const hasVideo = gt(len(videos), 0);
  const duration = ref("request.duration");
  const ratio = ref("bindings.ratio");
  const validDuration = {
    $or: [
      eq(duration, 0),
      eq(duration, -1),
      and(gte(duration, 4), lte(duration, conditional(isSeedance25, 30, 15))),
    ],
  };
  const videoURLItems = map(sorted(videos), "media", {
    type: "video_url",
    video_url: { url: ref("media.value") },
    role: "reference_video",
  });
  const audioURLItems = map(sorted(audios), "media", {
    type: "audio_url",
    audio_url: { url: ref("media.value") },
    role: "reference_audio",
  });

  return {
    id,
    providerId: id,
    version: "1.0.0",
    name: "Seedance v2 网关",
    vendor: "Seedance API",
    capability: "video",
    description: "适配 Seedance 网关 /v2/video/generate 与异步任务查询接口。",
    readmeIntro: "在系统渠道或自定义渠道中选择「Seedance v2 网关」，填写网关的 Base URL 和 API Key，再在模型字段中填写账户可用的 Seedance 模型 ID。",
    auth: bearer,
    requiresPublicMediaUrls: true,
    videoReferences: { layout: "content", token: "@Image{n}" },
    params: [
      ["model", "string", true, "model", "网关账户可用的 Seedance 模型 ID。"],
      ["prompt", "string", false, "content[type=text].text", "视频提示词。"],
      ["images", "media[]", false, "content[type=image_url]", "参考图、首帧或尾帧，按顺序编号。"],
      ["videos", "media[]", false, "content[type=video_url]", "参考视频，按顺序编号。"],
      ["audios", "media[]", false, "content[type=audio_url]", "参考音频，按顺序编号。"],
      ["duration", "integer", false, "duration", "输出时长秒数，支持 -1 智能时长。"],
      ["aspectRatio", "string", false, "ratio", "画幅比例。首帧或尾帧输入时使用 adaptive。"],
      ["resolution", "string", false, "resolution", "输出分辨率档位。"],
      ["generateAudio", "boolean", false, "generate_audio", "是否同步生成音频。"],
      ["watermark", "boolean", false, "watermark", "是否添加水印。"],
      ["seed", "integer", false, `providerOptions.${id}.seed`, "随机种子，范围为 -1 至 2147483647。"],
      ["return_last_frame", "boolean", false, `providerOptions.${id}.return_last_frame`, "是否返回最后一帧 PNG。"],
      ["draft", "boolean", false, `providerOptions.${id}.draft`, "Seedance 2.5 是否生成 480p 样片。"],
      ["draft_task_id", "string", false, `providerOptions.${id}.draft_task_id`, "Seedance 2.5 样片的 metadata.id。"],
      ["omni_reference_task_type", "string", false, `providerOptions.${id}.omni_reference_task_type`, "Seedance 2.5 全能参考任务类型。"],
      ["output_format", "string", false, `providerOptions.${id}.output_format`, "Seedance 2.5 输出格式：mp4 或 mov。"],
      ["callback_url", "string", false, `providerOptions.${id}.callback_url`, "任务状态变化时接收回调的公网 HTTPS 地址。"],
      ["execution_expires_after", "integer", false, `providerOptions.${id}.execution_expires_after`, "未完成任务的过期秒数，范围为 3600 至 259200。"],
    ],
    requestBindings: [
      {
        name: "ratio",
        value: conditional(hasFrames, "adaptive", coalesce(ref("request.aspectRatio"), "adaptive")),
      },
      { name: "draftTaskId", value: draftTaskId },
    ],
    validations: [
      { assert: gt(len(trim(model)), 0), message: "请填写 Seedance 上游模型 ID" },
      {
        assert: {
          $or: [
            hasDraftTask,
            gt(len(trim(ref("request.prompt"))), 0),
            gt(len(images), 0),
            gt(len(videos), 0),
            gt(len(audios), 0),
          ],
        },
        message: "请填写视频提示词或添加参考素材",
      },
      { assert: lte(len(images), conditional(isSeedance25, 30, 9)), message: "Seedance 图片数量超过当前型号限制" },
      { assert: lte(len(videos), conditional(isSeedance25, 10, 3)), message: "Seedance 视频数量超过当前型号限制" },
      { assert: lte(len(audios), conditional(isSeedance25, 10, 3)), message: "Seedance 音频数量超过当前型号限制" },
      { assert: validDuration, message: "Seedance 时长应为 -1 或当前型号支持的 4 秒起始范围" },
      { assert: imageRolesAllowed, message: "Seedance 图片 role 仅支持参考图、首帧和尾帧" },
      { assert: videoRolesAllowed, message: "Seedance 视频 role 仅支持参考视频" },
      { assert: audioRolesAllowed, message: "Seedance 音频 role 仅支持参考音频或参考音色" },
      { assert: lte(len(firstFrames), 1), message: "Seedance 最多支持一个首帧" },
      { assert: lte(len(lastFrames), 1), message: "Seedance 最多支持一个尾帧" },
      {
        assert: {
          $or: [eq(len(lastFrames), 0), eq(len(firstFrames), 1)],
        },
        message: "Seedance 尾帧必须同时提供首帧",
      },
      {
        assert: {
          $or: [
            eq(len(frameImages), 0),
            and(eq(len(referenceImages), 0), eq(len(videos), 0), eq(len(audios), 0)),
          ],
        },
        message: "Seedance 首尾帧不能与全能参考素材混用",
      },
      {
        assert: {
          $or: [isSeedance25, eq(len(audios), 0), gt(len(images), 0), hasVideo],
        },
        message: "Seedance 2.0 不支持纯音频任务",
      },
      {
        assert: {
          $or: [
            eq(len(images), 0),
            eq(len(filter(sorted(images), "media", { $publicHttpsUrl: ref("media.value") })), len(images)),
          ],
        },
        message: "Seedance 参考图片须使用公网 HTTPS 文件直链",
      },
      {
        assert: {
          $or: [
            eq(len(videos), 0),
            eq(len(filter(sorted(videos), "media", { $publicHttpsUrl: ref("media.value") })), len(videos)),
          ],
        },
        message: "Seedance 参考视频须使用公网 HTTPS 文件直链",
      },
      {
        assert: {
          $or: [
            eq(len(audios), 0),
            eq(len(filter(sorted(audios), "media", { $publicHttpsUrl: ref("media.value") })), len(audios)),
          ],
        },
        message: "Seedance 参考音频须使用公网 HTTPS 文件直链",
      },
      {
        assert: {
          $or: [eq(len(trim(draftTaskId)), 0), isSeedance25],
        },
        message: "样片升级仅支持 Seedance 2.5",
      },
      {
        assert: {
          $or: [
            eq(len(trim(draftTaskId)), 0),
            and(
              eq(len(trim(ref("request.prompt"))), 0),
              eq(len(images), 0),
              eq(len(videos), 0),
              eq(len(audios), 0),
              eq(duration, 0),
              { $in: [lower(ref("request.resolution")), ["1080p", "4k"]] },
            ),
          ],
        },
        message: "Seedance 样片升级仅接受 metadata.id 与 1080p 或 4k 成片分辨率",
      },
      {
        assert: {
          $or: [
            { $not: { $eq: [option("draft"), true] } },
            and(isSeedance25, eq(lower(ref("request.resolution")), "480p")),
          ],
        },
        message: "Seedance 2.5 样片模式必须使用 480p",
      },
      {
        assert: {
          $or: [
            eq(taskType, "auto"),
            and(isSeedance25, { $in: [taskType, ["reference", "edit", "extend"]] }),
          ],
        },
        message: "omni_reference_task_type 仅支持 Seedance 2.5 的 auto/reference/edit/extend",
      },
      {
        assert: {
          $or: [
            { $not: { $eq: [taskType, "edit"] } },
            and(isSeedance25, hasVideo, eq(ratio, "adaptive"), eq(duration, -1)),
          ],
        },
        message: "Seedance 2.5 edit 必须提供参考视频、adaptive 比例和 -1 智能时长",
      },
      {
        assert: {
          $or: [
            { $not: { $eq: [taskType, "extend"] } },
            and(isSeedance25, hasVideo, eq(ratio, "adaptive"), validDuration),
          ],
        },
        message: "Seedance 2.5 extend 必须提供参考视频和 adaptive 比例",
      },
    ],
    create: jsonCreate("/v2/video/generate", {
      model,
      content: conditional(hasDraftTask, [
        { type: "draft_task", draft_task: { id: ref("bindings.draftTaskId") } },
      ], {
        $concatArrays: [
          conditional(gt(len(trim(ref("request.prompt"))), 0), [{ type: "text", text: ref("request.prompt") }], []),
          map(sorted(images), "media", {
            type: "image_url",
            image_url: { url: ref("media.value") },
            role: coalesce(ref("media.role"), "reference_image"),
          }),
          videoURLItems,
          audioURLItems,
        ],
      }),
      duration: omit(conditional(hasDraftTask, null, ref("request.duration"))),
      resolution: omit(ref("request.resolution")),
      ratio: omit(conditional(hasDraftTask, null, ref("bindings.ratio"))),
      generate_audio: omit(conditional(hasDraftTask, null, ref("request.generateAudio"))),
      watermark: omit(ref("request.watermark")),
      seed: omit(option("seed")),
      return_last_frame: omit(option("return_last_frame")),
      draft: omit(conditional(hasDraftTask, null, option("draft"))),
      omni_reference_task_type: omit(conditional(hasDraftTask, null, option("omni_reference_task_type"))),
      output_format: omit(option("output_format")),
      callback_url: omit(option("callback_url")),
      execution_expires_after: omit(option("execution_expires_after")),
    }),
    poll: { method: "GET", path: "/v2/video/tasks/{{taskId}}", intervalSeconds: 5 },
    response: {
      taskId: ref("response.task.id"),
      status: coalesce(ref("response.task.status"), "pending"),
      message: coalesce(ref("response.task.error.message"), ref("response.task.error"), ref("response.error.message"), ref("response.message")),
      videos: coalesce(ref("response.task.outputs"), ref("response.task.metadata.content.video_url"), ref("response.task.metadata.content.file_url")),
      images: coalesce(ref("response.task.last_frame_url"), ref("response.task.metadata.content.last_frame_url")),
      usage: coalesce(ref("response.task.usage"), ref("response.task.metadata.usage")),
      errorPaths: ["task.error", "error.message", "error.code"],
      resultEphemeral: true,
    },
    notes: "提交和轮询走 Seedance 网关 /v2 接口；素材须为上游可直接下载的公网 HTTPS 文件直链。2.0 / fast / mini 最多 9 张图、3 个视频和 3 个音频，且不接受纯音频；2.5 最多 30 张图、10 个视频和 10 个音频，并支持纯音频。首尾帧与参考素材互斥。样片及 edit/extend 等参数通过 providerOptions 配置，详细规则以网关实际支持的模型和响应为准。视频和尾帧响应为 24 小时签名地址，由宿主立即下载保存。"
  };
}
