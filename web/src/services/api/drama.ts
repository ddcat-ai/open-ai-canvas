import { hasSkillLibraryAccess } from "@/lib/skill-access";
import { normalizeDramaSummary, type DramaSummaryResponse } from "@/lib/drama/workflow";
import { compactApiParams, http } from "@/services/api/request";
import type { Project } from "@/services/api/projects";
import type { ThinkingRequest } from "@/lib/text-thinking";
import type { VideoCapabilityConfig } from "@/lib/model-capabilities";

// 短剧自动制作：章节只承载小说原文，集是剧本、分镜与成片的基石。编排全部在服务端完成。

export type DramaModelChoice = {
    logicalModelId?: string;
    channelId?: string;
    modelKey?: string;
    label?: string;
    priceLabel?: string;
};

export type DramaCapability = "text" | "image" | "video";

/** 按文字步骤或参考图类型单独指定的模型；为空沿用同能力的默认模型。 */
export type DramaModelOverride = "bibleText" | "scriptText" | "promptText" | "characterImage" | "propImage" | "sceneImage";

export type DramaModels = Record<DramaCapability, DramaModelChoice> & Partial<Record<DramaModelOverride, DramaModelChoice>>;

export type DramaReviewMode = "sample" | "every" | "auto";
export type DramaSoundMode = "on_set" | "as_written" | "silent";

/** manual：先只跑剧本、分镜、设定与视频提示词，确认后手动开始生成参考图与视频；auto：一路跑到成片。 */
export type DramaMediaMode = "manual" | "auto";

export type DramaAssetMode = "portrait" | "turnaround" | "fourview" | "custom";

/** 角色/场景/道具参考图方案：保存的是全文提示词，用户看到的就是实际发送的内容。 */
export type DramaAssetSettings = {
    mode: DramaAssetMode;
    characterPrompt: string;
    scenePrompt: string;
    /** 老草稿可能没有这个字段，缺省按默认道具模板。 */
    propPrompt?: string;
    characterRatio: string;
    /** 角色 / 道具 / 场景参考图的分辨率档位（1k / 1.5k / 2k / 4k）；空串或缺省按该类所用图片模型的默认档位。 */
    resolution?: string;
    propResolution?: string;
    sceneResolution?: string;
    sourceSkillId?: string;
    sourceSkillName?: string;
    sourcePath?: string;
};

export type DramaAssetScheme = {
    mode: Exclude<DramaAssetMode, "custom">;
    name: string;
    description: string;
    ratio: string;
    frameHint: string;
    characterPrompt: string;
};

export type DramaAssetSchemeCatalog = { schemes: DramaAssetScheme[]; scenePrompt: string; propPrompt: string; characterVariables: string[]; sceneVariables: string[]; propVariables: string[] };

/** 剧情段怎么切：智能按场景与冲突切、单段不超过模型上限；固定每段 segmentSeconds 秒；范围在 segmentMin–MaxSeconds 之间。 */
export type DramaSegmentMode = "auto" | "fixed" | "range";

/**
 * 分镜规则：剧情段（一次视频调用）怎么切、镜头节奏、对白密度与转场。
 * 剧本提示词、镜头时长、剧情段切分与成片渲染共用；三种切段模式的数值都保留，切换模式不丢值。
 */
export type DramaStoryboardSettings = {
    segmentMode: DramaSegmentMode;
    segmentSeconds: number;
    segmentMinSeconds: number;
    segmentMaxSeconds: number;
    /** 镜头节奏五档，从快到慢；缺省为快节奏。 */
    pacing: DramaPacing;
    /** 对白密度三档预设或自定义；自定义时按下面四项计算镜头时长并写进提示词。 */
    dialogue: DramaDialogue;
    /** 自定义对白：语速（字/秒）、平均每隔多少秒一句、单句字数上限、台词后的气口（毫秒）。切回预设档也保留。 */
    speechRate?: number;
    lineSeconds?: number;
    lineMaxRunes?: number;
    linePauseMs?: number;
    transition: "auto" | "cut" | "fadeblack" | "fadewhite";
    transitionMs: number;
    /** 表演强度 1–10（1 内敛、5 自然、10 夸张外放）；只改变剧本与段视频提示词的写法。 */
    performance: number;
    /** 运镜动感 1–10（1 静态、5 有动机的运镜、10 强烈冲击）。 */
    cameraMotion: number;
};

export type DramaPacing = "rapid" | "fast" | "standard" | "relaxed" | "slow";
export type DramaDialogue = "dense" | "standard" | "sparse" | "custom";

/** 用户技能库里的一个技能文件，作为文字步骤（资产提取、分镜拆分、视频提示词）的写作方法。 */
export type DramaSkillRef = { skillId: string; skillName: string; path: string };

export type DramaRewriteStep = { model: DramaModelChoice; skill?: DramaSkillRef | null };

export type RewriteDramaEpisodeInput = { revision: number; prompt: DramaRewriteStep } & ({ scope: "storyboard_and_prompts"; script: DramaRewriteStep } | { scope: "prompts"; script?: never });

export type DramaTextThinking = Partial<Record<"bible" | "plan" | "script" | "prompt", ThinkingRequest>>;

export type DramaTransition = "cut" | "fadeblack" | "fadewhite";

export type DramaNovelDialogueMode = "verbatim" | "adapted";

export type DramaSettings = {
    mediaRetries?: number;
    confirmBatch?: boolean;
    confirmDelete?: boolean;
    passthrough?: boolean;
    imageConcurrency?: number;
    videoConcurrency?: number;
    novelDialogueMode?: DramaNovelDialogueMode;
    aspectRatio: string;
    episodeSeconds: number;
    stylePrompt: string;
    styleName: string;
    language: string;
    assets: DramaAssetSettings;
    storyboard: DramaStoryboardSettings;
    /** 为空时按内置格式撰写段视频提示词。 */
    promptSkill?: DramaSkillRef;
    /** 资产提取、分镜拆分的写作技能；为空按内置规则，输出结构始终由系统固定。 */
    bibleSkill?: DramaSkillRef;
    planSkill?: DramaSkillRef;
    scriptSkill?: DramaSkillRef;
    /** 剧情段视频分辨率档位（取自视频模型声明的分辨率）；缺省按模型默认。 */
    videoResolution?: string;
    soundMode?: DramaSoundMode;
    worldNotes?: string;
    reviewMode: DramaReviewMode;
    mediaMode: DramaMediaMode;
    concurrency: number;
    models: DramaModels;
    /** 各文字阶段独立的思考意图；缺省按对应模型默认值执行。 */
    textThinking?: DramaTextThinking;
    /** 每段最多随请求发送的图片数，0 为按视频模型上限。 */
    referenceLimit: number;
    /** 小说分集方式：chapter 每 chaptersPerEpisode 章一集，auto 由模型规划；空表示早期作品没有记录。分集完成后不能修改。 */
    episodeMode?: DramaEpisodeMode;
    chaptersPerEpisode?: number;
    /** 剧情段视频衔接方式；缺省按尾帧续接。 */
    videoContinuity?: DramaVideoContinuity;
    /** P1 稳定性与容灾：主模型抽风/限流时自动切换健康备用模型。 */
    autoFallbackModel?: boolean;
    /** P1 稳定性与容灾：画面/视频触发内容安全审核时自动合规润色重试。 */
    autoSafeRewrite?: boolean;
    /** P2 视觉一致性：主角参考图失败时不静默降级为纯文字生视频。 */
    strictCastReferences?: boolean;
    /** P2 成片质感：新场景开场段优先生成高清起幅关键帧，再交图生视频驱动动作。 */
    keyframeFirst?: boolean;
    fallbackModels?: Partial<Record<DramaCapability, DramaModelChoice>>;
};

/**
 * 剧情段视频衔接方式：tail_frame 第 2 段起用上一段最后一帧做首帧，同集各段按顺序生成；
 * parallel 每段只按角色/场景参考图独立生成，同集各段同时提交，适合按班次批量出片的渠道。
 */
export type DramaVideoContinuity = "scene_tail" | "tail_frame" | "parallel";

export type DramaStatus = "draft" | "running" | "paused" | "completed";

/** 单集素材类型：novel 小说需改编；script 剧本按原文拆镜；storyboard 分镜原样转录。剧本与分镜的台词逐字保留。 */
export type DramaSourceFormat = "novel" | "script" | "storyboard";

/** 分集方式：auto 由模型把小说章节规划成集；chapter 每章一集，适合逐集制作。 */
export type DramaEpisodeMode = "auto" | "chapter";

export type DramaEpisodeStage = "queued" | "script" | "prompts" | "review" | "video" | "render" | "done";

export type DramaMediaStatus = "" | "draft" | "queued" | "running" | "ready" | "failed" | "stale" | "skipped";

export type DramaNextActionKind = "start" | "resume" | "release_media" | "review" | "edit_final" | "retry_failed" | "wait" | "complete" | "blocked";

export type DramaNextAction = {
    action: DramaNextActionKind;
    reason: string;
    nextEpisodeId?: string;
    nextEpisodeNumber?: number;
    nextSegmentIndex?: number;
    requiresConfirmation: boolean;
    recoverableCount: number;
    failedCount: number;
    awaitingMediaCount: number;
};

export type DramaWorkflowStep = {
    key: "script" | "prompts" | "media" | "final" | string;
    label: string;
    state: "todo" | "active" | "done" | "blocked" | string;
    done: number;
    total: number;
    detail: string;
};

export type DramaWorkflowSnapshot = {
    phase: "setup" | "writing" | "review" | "media" | "final" | "blocked" | string;
    phaseLabel: string;
    outcome?: "in_progress" | "succeeded" | "success_with_warning" | "partial" | "failed" | string;
    progress: number;
    completedEpisodes: number;
    totalEpisodes: number;
    runningJobs: number;
    queuedJobs: number;
    failedItems: number;
    warningItems?: number;
    reviewItems: number;
    awaitingMediaCount: number;
    steps: DramaWorkflowStep[];
    primaryAction: DramaNextAction;
};

export type DramaProductionView = {
    revision: number;
    status: DramaStatus;
    stage: "bible" | "produce" | "done";
    pauseReason: string;
    nextAction: DramaNextAction;
    settings: DramaSettings;
    budgetMicrocredits: number;
    /** 作品已实际扣费：流水线任务加关联精修画布上的生成任务，按计费订单的实收汇总。 */
    spentMicrocredits: number;
    /** 其中精修画布上的实收。 */
    canvasSpentMicrocredits: number;
    /** 尚未结算订单的冻结额（冻结中）；预算按 spent + held 判断。 */
    heldMicrocredits: number;
    planDone: boolean;
    /** 草稿保存了创建页表单，打开时回到创建页继续编辑。 */
    hasDraftForm?: boolean;
    planCursor: number;
    sampleApproved: boolean;
    assetsReleased: boolean;
    logline: string;
    extractedWorld?: string;
    tone: string;
    /** 只统计已加入制作的章节；reserved* 是导入时未选中、尚未加入制作的原著章节。 */
    chapterCount: number;
    wordCount: number;
    reservedChapterCount: number;
    reservedWordCount: number;
};

/** 按剧情段统计的单集进度；videoGenerated 是持有视频的段数（含已过期的旧视频）。 */
export type DramaEpisodeStats = { segments: number; promptReady: number; videoReady: number; videoGenerated: number; failed: number };

export type DramaEpisodeRow = {
    passthrough?: boolean;
    id: string;
    number: number;
    title: string;
    synopsis: string;
    stage: DramaEpisodeStage;
    sourceFormat: DramaSourceFormat;
    error: string;
    warning?: string;
    shotCount: number;
    durationMs: number;
    approved: boolean;
    mediaReleased: boolean;
    awaitingMedia: boolean;
    rewriteReviewRequired?: boolean;
    finalResourceId?: string;
    finalStale: boolean;
    stats: DramaEpisodeStats;
    revision: number;
    updatedAt: string;
};

export type DramaInboxItem = {
    id: string;
    kind: "media_ready" | "review" | "episode_error" | "episode_warning" | "paused" | "cast_failed" | "segment_failed";
    severity: "info" | "warning" | "error";
    title: string;
    detail: string;
    episodeId?: string;
    castId?: string;
    castKind?: DramaCastKind;
    episodeNumber?: number;
    segmentIndex: number;
    media?: "prompt" | "video";
};

export type DramaRetryScope = "all" | "images" | "videos";

export type DramaSummary = {
    project: Project;
    production: DramaProductionView;
    workflow: DramaWorkflowSnapshot;
    episodes: DramaEpisodeRow[];
    jobCounts: Partial<Record<"queued" | "running" | "succeeded" | "failed" | "canceled", number>>;
    inbox: DramaInboxItem[];
    inboxCount: number;
    inboxFailureCount: number;
    inboxRetryCounts: Record<Exclude<DramaRetryScope, "all">, number>;
    castCount: number;
};

export type DramaShot = {
    deleteAfter?: string;
    sourceNumber?: string;
    id: string;
    projectId: string;
    episodeId: string;
    position: number;
    segmentIndex: number;
    segmentTitle: string;
    scene: string;
    sceneCastId?: string;
    castIdsJson: string;
    lookCastIdsJson: string;
    propIdsJson: string;
    speaker: string;
    dialogue: string;
    action: string;
    shotSize: string;
    camera: string;
    transition: DramaTransition | "";
    durationMs: number;
    imagePrompt: string;
    videoPrompt: string;
    sourceQuote: string;
};

export type DramaEpisode = {
    passthrough?: boolean;
    id: string;
    projectId: string;
    number: number;
    title: string;
    synopsis: string;
    hook: string;
    cliffhanger: string;
    chapterIdsJson: string;
    /** 旧集为空串，按小说处理。 */
    sourceFormat: DramaSourceFormat | "";
    novelDialogueMode?: DramaNovelDialogueMode;
    stage: DramaEpisodeStage;
    error: string;
    warning?: string;
    shotCount: number;
    durationMs: number;
    approved: boolean;
    rewriteReviewRequired?: boolean;
    finalResourceId?: string;
    finalStale: boolean;
    subtitleSrt: string;
    revision: number;
};

export type DramaJob = {
    autoRetry?: number;
    retryLimit?: number;
    nextRetryAt?: string;
    id: string;
    kind: "bible" | "plan" | "cast_image" | "cast_extract" | "script" | "segment_prompt" | "segment_video" | "render" | "compose";
    status: "queued" | "running" | "succeeded" | "failed" | "canceled";
    label: string;
    error?: string;
    episodeId?: string;
    shotId?: string;
    taskId?: string;
    costMicrocredits: number;
    attempt: number;
    createdAt: string;
    startedAt?: string;
    finishedAt?: string;
    updatedAt: string;
    /** 生成中任务的上游进度文案（如“候车 · 前面 3 条”），上游已接收任务时才有。 */
    providerStage?: string;
    /** 任务当前阶段与流式文字已输出字符数。 */
    taskStage?: string;
    progress?: number;
    textChars?: number;
    cancelable?: boolean;
    /** 排队作业还没提交的原因（作品暂停、账号同时任务已满、本类同时生成数已满）；下一轮就会提交时为空。 */
    wait?: string;
};

export type DramaJobTask = {
    id: string;
    status: string;
    stage?: string;
    operation?: string;
    model: string;
    modelLabel: string;
    prompt: string;
    params: Record<string, string>;
    error?: string;
    mediaStage?: string;
    progress?: number;
    textChars?: number;
    createdAt: string;
    startedAt?: string;
    completedAt?: string;
    resultMode?: string;
    resultText?: string;
    resourceIds?: string[];
};

export type DramaJobAttempt = { taskId?: string; status: string; error?: string; costMicrocredits: number; at: string; task?: DramaJobTask };

export type DramaJobDetail = { job: DramaJob; target: string; attempts: DramaJobAttempt[] };

/** reserved / episodeNumber 只在原著目录（listDramaChapters）里给出：尚未加入制作、以及使用这一章的第一集。 */
export type DramaChapterRef = { id: string; title: string; position: number; wordCount: number; sourceExcerpt?: string; revisitReason?: string; reserved?: boolean; episodeNumber?: number };

export type DramaEpisodeDetail = {
    sourceIssue?: string;
    episode: DramaEpisode;
    finalDurationMs?: number;
    shots: DramaShot[];
    /** 剧情段是视频生成单位：一段一次调用视频模型，对白与音效由视频模型生成。 */
    segments: DramaSegment[];
    chapters: DramaChapterRef[];
    jobs: DramaJob[];
    scriptJob?: DramaJob;
    composeJob?: DramaJob;
    /** 原文台词与镜头台词的逐句核对；章节被多集共用或还没有镜头时不提供。 */
    dialogueCheck?: DramaDialogueCheck;
};

/** missing 按本集编写方式列出缺失的台词或原文出处，最多 30 句，missingCount 是总数。 */
export type DramaDialogueCheck = { mode?: DramaNovelDialogueMode | "transcription"; sourceLines: number; missingCount: number; missing: string[]; issue?: string };

/** 剧情段视频提示词的撰写状态：none 无记录、stale 镜头或设定改过后过期。 */
export type DramaSegmentPromptStatus = "none" | "queued" | "running" | "ready" | "stale" | "failed" | "conflict" | "review" | "skipped";

/** 一个剧情段；videoPrompt 为生效内容（手动改写优先），generated 为模型撰写的版本。 */
export type DramaSegment = {
    id: string;
    /** 段版本；从画布采用视频时用于乐观并发校验。 */
    revision: number;
    index: number;
    title: string;
    shotIds: string[];
    durationMs: number;
    videoPrompt: string;
    generated: string;
    custom: boolean;
    promptStatus: DramaSegmentPromptStatus;
    promptError?: string;
    videoStatus: DramaMediaStatus;
    videoResourceId?: string;
    videoDurationMs?: number;
    videoContentDurationMs?: number;
    tailFrameResourceId?: string;
    /** 当前视频进入成片的秒数，与成片时间线一致。 */
    videoSeconds?: number;
    videoError?: string;
    /** 视频已生成，只是后处理（如抽尾帧）失败；可重新处理已有视频，不重新生成。 */
    videoReprocessable?: boolean;
    videoModel: DramaModelChoice;
    /** auto 按本段镜头自动取参考图；custom 为手动指定发送顺序。 */
    referenceMode: "auto" | "custom";
    audioReferenceMode: "auto" | "custom";
    request: DramaSegmentRequest;
    promptJob?: DramaJob;
    videoJob?: DramaJob;
    /** 视频已请求但尚未提交时，调度实际卡住的原因（等待上一段、参考图、放行或制作暂停）。 */
    videoWait?: string;
};

/** 参考图编号与提交顺序一致；sent=false 表示未就绪或超过模型上限，不随请求发送。 */
export type DramaSegmentReference = { castId: string; label: string; kind: DramaCastKind | "image"; name: string; resourceId?: string; sent: boolean };

export type DramaReferenceImage = { resourceId: string; name: string };
export type DramaSegmentReferencePatch = {
    referenceCastIds?: string[];
    autoReferences?: boolean;
    referenceImages?: DramaReferenceImage[];
    audioCastIds?: string[];
    autoAudioReferences?: boolean;
    mentionReference?: string;
    prioritizeReference?: string;
    expectedRevision?: number;
    referencePrompt?: string;
};

/**
 * 生成本段视频时实际发送的内容，与提交同一函数计算。
 * operation：image_to_video（上一段最后一帧作首帧）、reference_to_video（参考图）、text_to_video。
 * firstFramePending：上一段视频还没生成，本段要等它完成后才能提交。
 */
export type DramaSegmentRequest = {
    reviewNotes?: string[];
    operation: "image_to_video" | "reference_to_video" | "text_to_video" | "";
    seconds: number;
    maxVideoSeconds: number;
    /** 作品画幅；size / resolution 是实际发送的画面参数：声明比例的模型发 size，用分辨率标签表达横竖的模型发 resolution（如 768p竖）。 */
    aspectRatio: string;
    size?: string;
    resolution?: string;
    /** 视频模型的提示词字符上限（含开头的参考图说明）；缺省表示未声明。 */
    promptMaxChars?: number;
    /** 视频模型同步生成对白与音效；false 时本段视频没有声音。 */
    generateAudio: boolean;
    firstFrameResourceId?: string;
    firstFramePending: boolean;
    tailFrameAsReference?: boolean;
    references: DramaSegmentReference[];
    referenceAttachmentsOnly?: boolean;
    /** 本段最多随请求发送的参考图张数（已扣除首帧并受每段上限约束）；modelMaxImages 是模型声明的图片上限。 */
    referenceCapacity: number;
    modelMaxImages: number;
    /** 有参考图因“每段最多参考图”设置而未发送。 */
    referenceLimited?: boolean;
    header: string;
    warning?: string;
    /** 提示词正文里不属于本段的“参考图N”；存在时服务端拒绝生成视频。 */
    unknownReferences?: string[];
    /** 自动或手动选择的角色音色；sent 的作为“参考音频N”随请求发送，否则 note 说明原因。 */
    audioReferences?: DramaSegmentAudioReference[];
    /** 视频模型声明的参考音频上限，0 或缺省表示不支持参考音频。 */
    modelMaxAudios?: number;
};
export type DramaSegmentAudioReference = { castId: string; name: string; label?: string; resourceId: string; sent: boolean; note?: string };

export type DramaCastKind = "character" | "prop" | "scene";

export type DramaCast = {
    id: string;
    projectId: string;
    kind: DramaCastKind;
    category?: string;
    name: string;
    aliasesJson: string;
    role: string;
    description: string;
    appearance: string;
    imagePrompt?: string;
    imageStyleId?: string;
    imageStyleName?: string;
    imageStylePrompt?: string;
    sourceProjectId?: string;
    sourceCastId?: string;
    voiceInstructions: string;
    importance: number;
    imageResourceId?: string;
    imageStatus: DramaMediaStatus;
    imageVersion: number;
    locked: boolean;
    position: number;
    /** 角色指定的声音（声音库条目）与样本音频；支持参考音频的视频模型在该角色开口的剧情段带上样本。 */
    voiceProfileId?: string;
    voiceSampleResourceId?: string;
    /** 非空表示这是 parentId 角色的一套造型：lookName 造型名，lookFromChapter / lookToChapter 默认适用的原著章节（从 1 起，0 不限）。 */
    parentId?: string;
    lookName?: string;
    lookFromChapter?: number;
    lookToChapter?: number;
};

export type DramaListItem = {
    project: Project;
    status: DramaStatus;
    stage: string;
    pauseReason: string;
    episodeCount: number;
    doneCount: number;
    coverResourceId?: string;
    coverResourceIds?: string[];
    aspectRatio: string;
    styleName?: string;
    spentMicrocredits: number;
    /** 尚未结算订单的冻结额，口径同 DramaProductionView.heldMicrocredits。 */
    heldMicrocredits: number;
    updatedAt: string;
    /** 同 DramaProductionView.hasDraftForm。 */
    hasDraftForm?: boolean;
};

export type DramaListPage = { items: DramaListItem[]; page: number; pageSize: number; total: number; hasMore: boolean; statusCounts: Partial<Record<DramaStatus | "all", number>> };

/**
 * imageResolutions / defaultImageResolution / imageRatios 仅图片模型：可指定的参考图分辨率档位、默认档位，
 * 以及能按默认档位准确出图的参考图画幅（给不出的画幅会被服务端拒绝，而不是悄悄出方图）。
 */
export type DramaModelOption = {
    choice: DramaModelChoice;
    capability: DramaCapability;
    label: string;
    icon?: string;
    priceLabel: string;
    maxVideoSeconds?: number;
    videoDuration?: VideoCapabilityConfig["duration"];
    maxAudios?: number;
    /** 仅视频模型：能使用上一段尾帧续接。 */
    tailFrameChain?: boolean;
    /** 仅视频模型：能准确给出的作品画幅；不含作品画幅的模型不能用于该作品。 */
    videoRatios?: string[];
    /** 仅视频模型：是否同步生成对白与音效；false 时剧情段视频没有声音。 */
    generateAudio?: boolean;
    /** 仅视频模型：作品可指定的分辨率档位与模型默认档位；为空表示不提供可选分辨率。 */
    videoResolutions?: string[];
    defaultVideoResolution?: string;
    imageResolutions?: string[];
    defaultImageResolution?: string;
    imageRatios?: string[];
};

/** 平台目录里有、但短剧流水线无法使用的模型及原因；前端置灰展示。 */
export type DramaModelUnavailable = { choice: DramaModelChoice; reason: string };

export type DramaModelCatalog = { defaults: DramaModels; options: Record<DramaCapability, DramaModelOption[]>; unavailable?: Partial<Record<DramaCapability, DramaModelUnavailable[]>> };

export type DramaEstimate = {
    episodes: number;
    shots: number;
    images: number;
    videos: number;
    textCalls: number;
    minMicrocredits: number;
    maxMicrocredits: number;
    sampleMicrocredits: number;
    priced: boolean;
    note: string;
    durationMinutes: number;
};

export type CreateDramaInput = {
    name: string;
    chapters: Array<{ title: string; text: string }>;
    settings: Partial<DramaSettings>;
    budgetMicrocredits: number;
    start: boolean;
    sourceFormat: DramaSourceFormat;
    /** 剧本与分镜总是每章一集，服务端忽略 auto。 */
    episodeMode: DramaEpisodeMode;
    /** 先加入制作的章节下标（从 0 起）；不传表示全部。其余章节保存为预留章节，之后可在制作台加入。 */
    selectedChapters?: number[];
    /** start=false 时随草稿保存的创建页表单，回到创建页时原样回填。 */
    draft?: DramaDraftForm;
};

/** 草稿回填所需的原始正文与画风 ID；章节按当前分集方式从原始正文重新拆分。 */
export type DramaDraftForm = { sourceText: string; styleId?: string };

export type DramaDraft = {
    projectId: string;
    name: string;
    sourceFormat: DramaSourceFormat;
    settings: DramaSettings;
    budgetMicrocredits: number;
    /** 加入制作的章节下标（从 0 起）。 */
    selectedChapters: number[];
    chapterCount: number;
    form: DramaDraftForm;
};

function withoutRestrictedSkillRefs<T extends { settings?: Partial<DramaSettings> }>(input: T): T {
    if (hasSkillLibraryAccess() || !input.settings) return input;
    const { bibleSkill, planSkill, scriptSkill, promptSkill, ...settings } = input.settings;
    return { ...input, settings };
}

const base = (projectId: string) => `/dramas/${encodeURIComponent(projectId)}`;

export function listDramas(params: { page: number; pageSize: number; q?: string; status?: DramaStatus }, signal?: AbortSignal) {
    return http.get<DramaListPage>("/dramas", { params: compactApiParams(params), signal });
}

export function getDramaAssetSchemes() {
    return http.get<DramaAssetSchemeCatalog>("/dramas/asset-schemes");
}

export function getDramaModels() {
    return http.get<DramaModelCatalog>("/dramas/models");
}

export function estimateDrama(input: { chapterCount: number; wordCount: number; settings: Partial<DramaSettings>; episodeMode?: DramaEpisodeMode }, signal?: AbortSignal) {
    return http.post<DramaEstimate>("/dramas/estimate", withoutRestrictedSkillRefs(input), { signal });
}

export function createDrama(input: CreateDramaInput) {
    const canUseSkills = hasSkillLibraryAccess();
    const skillChoices: Record<string, DramaSkillRef | null> = {};
    for (const key of ["bibleSkill", "planSkill", "scriptSkill", "promptSkill"] as const) {
        if (!canUseSkills || Object.hasOwn(input.settings, key)) skillChoices[key] = canUseSkills ? (input.settings[key] ?? null) : null;
    }
    return http.post<DramaSummaryResponse>("/dramas", { ...input, settings: { ...input.settings, ...skillChoices } }, { timeout: 120_000 }).then(normalizeDramaSummary);
}

export function getDramaDraft(projectId: string, signal?: AbortSignal) {
    return http.get<DramaDraft>(`${base(projectId)}/draft`, { signal });
}

/** 整体替换从未开工的草稿；start=true 时替换后直接开工。 */
export function saveDramaDraft(projectId: string, input: CreateDramaInput) {
    return http.put<DramaSummaryResponse>(`${base(projectId)}/draft`, withoutRestrictedSkillRefs(input), { timeout: 120_000 }).then(normalizeDramaSummary);
}

export function deleteDrama(projectId: string) {
    return http.delete<{ deleted: boolean }>(base(projectId));
}

export function getDrama(projectId: string, signal?: AbortSignal) {
    return http.get<DramaSummaryResponse>(base(projectId), { signal }).then(normalizeDramaSummary);
}

export function updateDramaSettings(projectId: string, input: { settings?: DramaSettings; budgetMicrocredits?: number; expectedRevision?: number }) {
    return http.patch<DramaSummaryResponse>(`${base(projectId)}/settings`, withoutRestrictedSkillRefs(input)).then(normalizeDramaSummary);
}

export function startDrama(projectId: string) {
    return http.post<DramaSummaryResponse>(`${base(projectId)}/start`).then(normalizeDramaSummary);
}

export function pauseDrama(projectId: string) {
    return http.post<DramaSummaryResponse>(`${base(projectId)}/pause`).then(normalizeDramaSummary);
}

export function retryFailedDrama(projectId: string, scope: DramaRetryScope) {
    const path = `${base(projectId)}/retry-failed`;
    return http.post<{ segments: number; casts: number }>(scope === "all" ? path : `${path}/${scope}`);
}

export function listDramaJobs(projectId: string, limit = 60, signal?: AbortSignal) {
    return http.get<{ jobs: DramaJob[] }>(`${base(projectId)}/jobs`, { params: { limit }, signal });
}

export function getDramaJob(projectId: string, jobId: string, signal?: AbortSignal) {
    return http.get<DramaJobDetail>(`${base(projectId)}/jobs/${encodeURIComponent(jobId)}`, { signal });
}

export function cancelDramaJob(projectId: string, jobId: string) {
    return http.post<DramaJob>(`${base(projectId)}/jobs/${encodeURIComponent(jobId)}/cancel`);
}

export function getDramaChapter(projectId: string, chapterId: string, signal?: AbortSignal) {
    return http.get<{ chapter: { id: string; title: string; sourceText: string; wordCount: number; position: number } }>(`${base(projectId)}/chapters/${encodeURIComponent(chapterId)}`, { signal });
}

export function getDramaEpisode(projectId: string, episodeId: string, signal?: AbortSignal) {
    return http.get<DramaEpisodeDetail>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}`, { signal });
}

export function updateDramaEpisode(projectId: string, episodeId: string, patch: { title?: string; sourceFormat?: DramaSourceFormat }) {
    return http.patch<{ episode: DramaEpisode }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}`, patch);
}

export function renameDramaEpisode(projectId: string, episodeId: string, title: string) {
    return updateDramaEpisode(projectId, episodeId, { title });
}

/** 新增一集：原文直接成为新的一集，单集最多 1.2 万字。不传 anchorEpisodeId 时追加到末尾，传了插到那一集之前或之后，后续集号顺延。 */
export function addDramaEpisode(projectId: string, input: { title: string; text: string; sourceFormat: DramaSourceFormat; passthrough?: boolean; anchorEpisodeId?: string; position?: "before" | "after" }) {
    return http.post<DramaEpisodeDetail>(`${base(projectId)}/episodes`, input, { timeout: 60_000 });
}

/**
 * 删除一集，后续集号前移一位，只属于这一集的原文退回原著目录。生成过视频时 confirm 必须是“第 N 集”，
 * 否则返回 reason=drama_episode_confirm_required，details.confirmText 是当前应输入的文字。
 */
export function deleteDramaEpisode(projectId: string, episodeId: string, confirm?: string) {
    return http.delete<{ deleted: boolean }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}`, { params: compactApiParams({ confirm }) });
}

/** 修改原文；已写好的剧本不会自动重写，需要再点重新改编。 */
/** 原著目录：全部章节（含导入时未选中的预留章节），不含原文。 */
export function listDramaChapters(projectId: string, signal?: AbortSignal) {
    return http.get<{ chapters: DramaChapterRef[] }>(`${base(projectId)}/chapters`, { signal });
}

/** 把预留章节加入制作：按章节顺序建成新的集追加在末尾；chaptersPerEpisode 不传沿用作品设置。 */
export function produceDramaChapters(projectId: string, input: { chapterIds: string[]; chaptersPerEpisode?: number }) {
    return http.post<{ episodeIds: string[] }>(`${base(projectId)}/chapters/produce`, input);
}

export function updateDramaChapter(projectId: string, chapterId: string, patch: { title?: string; text?: string }) {
    return http.patch<{ chapter: { id: string; title: string; sourceText: string; wordCount: number; position: number } }>(`${base(projectId)}/chapters/${encodeURIComponent(chapterId)}`, patch);
}

/** 在镜头前或后插入一个空镜头，归入同一剧情段。 */
export function insertDramaShot(projectId: string, shotId: string, position: "before" | "after" | "segment_after") {
    return http.post<{ shot: DramaShot }>(`${base(projectId)}/shots/${encodeURIComponent(shotId)}/insert`, { position });
}

export function deleteDramaShot(projectId: string, shotId: string) {
    return http.delete<{ deleted: boolean }>(`${base(projectId)}/shots/${encodeURIComponent(shotId)}`);
}

export function scheduleDramaShotDeletion(projectId: string, shotId: string) {
    return http.delete<{ deleteAfter: string }>(`${base(projectId)}/shots/${encodeURIComponent(shotId)}?undo=1`);
}

export function undoDramaShotDeletion(projectId: string, shotId: string) {
    return http.post(`${base(projectId)}/shots/${encodeURIComponent(shotId)}/undo-delete`);
}

export function insertFirstDramaShot(projectId: string, episodeId: string) {
    return http.post<{ shot: DramaShot }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/shots`);
}

export function approveDramaEpisode(projectId: string, episodeId: string, input?: { useExistingPrompts: true; revision: number }) {
    const path = `${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/approve`;
    return input ? http.post<DramaEpisodeDetail>(path, input) : http.post<DramaEpisodeDetail>(path);
}

export function rescriptDramaEpisode(projectId: string, episodeId: string) {
    return http.post<DramaEpisodeDetail>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/rescript`);
}

export function rewriteDramaEpisode(projectId: string, episodeId: string, input: RewriteDramaEpisodeInput) {
    return http.post<DramaEpisodeDetail>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/rewrite`, input);
}

export function saveDramaFinal(projectId: string, episodeId: string, resourceId: string, revision: number, signal: AbortSignal) {
    return http.put<DramaEpisode>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/final`, { resourceId, revision }, { signal });
}

export type DramaShotPatch = Partial<Pick<DramaShot, "speaker" | "dialogue" | "action" | "shotSize" | "camera" | "imagePrompt" | "videoPrompt">> & { transition?: DramaTransition; durationSeconds?: number };

/** 让文本模型（重新）撰写指定剧情段的完整视频提示词。 */
export function writeDramaSegmentPrompts(projectId: string, episodeId: string, segments: number[]) {
    return http.post<{ queued: number }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/prompts`, { segments });
}

/** 保存整段视频提示词改写；传空串恢复为模型撰写的版本。 */
export function updateDramaSegment(projectId: string, episodeId: string, index: number, videoPromptOverride: string, expectedRevision?: number) {
    return http.patch<{ saved: boolean }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/${index}`, { videoPromptOverride, expectedRevision });
}

/** 指定本段参考图（顺序即编号，空数组表示不发参考图）；传 null 恢复按镜头自动取。模型撰写的提示词会标记过期。 */
export function updateDramaSegmentReferences(projectId: string, episodeId: string, index: number, patch: DramaSegmentReferencePatch) {
    return http.patch<{ saved: boolean }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/${index}`, patch);
}

export function updateDramaShot(projectId: string, shotId: string, patch: DramaShotPatch) {
    return http.patch<{ shot: DramaShot }>(`${base(projectId)}/shots/${encodeURIComponent(shotId)}`, patch);
}

export function listDramaCast(projectId: string, signal?: AbortSignal) {
    return http.get<{ cast: DramaCast[] }>(`${base(projectId)}/cast`, { signal });
}

export type DramaCastImageStyle = Pick<DramaCast, "imageStyleId" | "imageStyleName" | "imageStylePrompt">;
export type CreateDramaCastInput = DramaCastImageStyle & { kind: DramaCastKind; category?: string; name: string; appearance: string; description?: string; imagePrompt?: string };

export function createDramaCast(projectId: string, input: CreateDramaCastInput) {
    return http.post<{ cast: DramaCast }>(`${base(projectId)}/cast`, input);
}

export function importDramaCast(projectId: string, input: { sourceProjectId: string; castIds: string[]; matchByName: boolean; replaceExisting: boolean }) {
    return http.post<{ imported: number; skipped: number; cast: DramaCast[] }>(`${base(projectId)}/cast/import`, input);
}

export type DramaSpreadsheetImportRow = {
    key: string;
    sheet: string;
    row: number;
    name: string;
    kind: string;
    state: string;
    aliases?: string[];
    imageName?: string;
    action: "create" | "update" | "skip" | "error";
    castId?: string;
    errors?: string[];
};

export type DramaSpreadsheetImportResult = {
    dryRun: boolean;
    totalRows: number;
    validRows: number;
    errorRows: number;
    imported: number;
    updated: number;
    skipped: number;
    warnings?: string[];
    rows: DramaSpreadsheetImportRow[];
};

export function importDramaCastSpreadsheet(projectId: string, file: File, options: { dryRun?: boolean; replaceExisting?: boolean } = {}) {
    const form = new FormData();
    form.append("file", file);
    if (options.dryRun) form.append("dryRun", "true");
    if (options.replaceExisting) form.append("replaceExisting", "true");
    return http.post<DramaSpreadsheetImportResult>(`${base(projectId)}/cast/spreadsheet-import`, form);
}

/** 按外观、独立风格和参考图方案编排提示词；不保存，也不调用模型。 */
export function rebuildDramaCastImagePrompt(projectId: string, castId: string, input: DramaCastImageStyle & { appearance?: string }) {
    return http.post<{ imagePrompt: string }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/image-prompt`, input);
}

export type DramaCastPatch = Partial<Pick<DramaCast, "name" | "category" | "appearance" | "description" | "voiceInstructions" | "locked" | "imagePrompt">> & DramaCastImageStyle & { aliases?: string[] };

export function updateDramaCast(projectId: string, castId: string, patch: DramaCastPatch) {
    return http.patch<{ cast: DramaCast }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}`, patch);
}

/**
 * 用已上传或画布采用的图片资源替换参考图并锁定；restyleSegments=true 时引用它的剧情段视频标记过期。
 * origin.source=canvas 时版本记录标为“来自画布”，taskId 是产出这张图的画布生成任务（可省略）。
 */
export function setDramaCastImage(projectId: string, castId: string, resourceId: string, restyleSegments: boolean, origin?: { source: "canvas"; taskId?: string }) {
    return http.put<{ cast: DramaCast; affectedSegments: number; unchanged?: boolean }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/image`, {
        resourceId,
        restyleSegments,
        ...(origin ? { source: origin.source, taskId: origin.taskId || "" } : {}),
    });
}

/** 为角色指定声音：voiceProfileId 从声音库选，sampleResourceId 是刚上传或录制的样本（自动登记到声音库）。 */
export function setDramaCastVoice(projectId: string, castId: string, input: { voiceProfileId?: string; sampleResourceId?: string; voiceName?: string; restyleSegments: boolean }) {
    return http.put<{ cast: DramaCast; affectedSegments: number }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/voice`, input);
}

export function clearDramaCastVoice(projectId: string, castId: string, restyleSegments: boolean) {
    return http.delete<{ cast: DramaCast; affectedSegments: number }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/voice`, { params: compactApiParams({ restyleSegments: restyleSegments ? "true" : undefined }) });
}

/** 保存造型草稿，不自动生图；imagePrompt 留空按外观描述生成，章节从 1 起，0 不限。 */
export function addDramaCastLook(projectId: string, castId: string, input: DramaCastImageStyle & { lookName: string; appearance: string; imagePrompt?: string; fromChapter?: number; toChapter?: number }) {
    return http.post<{ look: DramaCast }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/looks`, input);
}

export function updateDramaCastLook(projectId: string, lookId: string, input: DramaCastImageStyle & { lookName?: string; appearance?: string; imagePrompt?: string; fromChapter?: number; toChapter?: number; restyleSegments?: boolean }) {
    return http.patch<{ look: DramaCast; affectedSegments: number }>(`${base(projectId)}/looks/${encodeURIComponent(lookId)}`, input);
}

export function deleteDramaCastLook(projectId: string, lookId: string, restyleSegments: boolean) {
    return http.delete<{ affectedSegments: number }>(`${base(projectId)}/looks/${encodeURIComponent(lookId)}`, { params: compactApiParams({ restyleSegments: restyleSegments ? "true" : undefined }) });
}

export function getDramaCastImpact(projectId: string, castId: string, signal?: AbortSignal) {
    return http.get<{ segments: number; episodes: number }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/impact`, { signal });
}

/** restyleSegments=true 时引用该设定的剧情段视频标记过期，需要重新生成；段提示词保持不变。 */
export function regenerateDramaCast(projectId: string, castId: string, restyleSegments: boolean) {
    return http.post<{ affectedSegments: number }>(`${base(projectId)}/cast/${encodeURIComponent(castId)}/regenerate`, { restyleSegments });
}

/** 重新处理已生成但后处理失败的段视频：重放原任务结果，不重新生成、不扣费。 */
export function reprocessDramaSegmentVideo(projectId: string, episodeId: string, segmentIndex: number) {
    return http.post<{ reprocessing: boolean }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/${segmentIndex}/reprocess`);
}

/** 按剧情段生成视频；段会按顺序提交，第 2 段起等上一段最后一帧。可同时换视频模型。 */
export function generateDramaSegments(projectId: string, episodeId: string, input: { segments: number[]; videoModel?: DramaModelChoice; onlySelected?: true }) {
    return http.post<{ queued: number }>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/generate`, input);
}

export function regenerateDramaCasts(projectId: string, kind: DramaCastKind, restyleSegments: boolean) {
    return http.post<{ queued: number; skipped: number; affectedSegments: number }>(`${base(projectId)}/cast/regenerate-all`, { kind, restyleSegments });
}

/** 手动模式下放行生成：assets 只生成参考图，episodes 生成指定集的参考图与段视频，all 全部开始。 */
export function releaseDramaMedia(projectId: string, target: "assets" | "episodes" | "all", episodeIds?: string[]) {
    return http.post<DramaSummaryResponse>(`${base(projectId)}/media/release`, { target, ...(episodeIds ? { episodeIds } : {}) }).then(normalizeDramaSummary);
}

// ===== 精修画布 =====

/** 服务端稳定原因：预算已用完（含画布精修）、采用时剧情段刚被修改，以及删除生成过视频的集需要输入确认。 */
export const DRAMA_ERROR_REASON = { budgetExhausted: "drama_budget_exhausted", segmentChanged: "drama_segment_changed", episodeConfirmRequired: "drama_episode_confirm_required" } as const;

export type DramaTakeKind = "cast" | "video" | "final";
/** pipeline 流水线生成；upload 制作台上传；canvas 从精修画布采用。 */
export type DramaTakeSource = "pipeline" | "upload" | "canvas";

export type DramaTake = {
    id: string;
    ownerId: string;
    kind: DramaTakeKind;
    version: number;
    resourceId: string;
    taskId?: string;
    prompt: string;
    durationMs?: number;
    contentDurationMs?: number;
    source: DramaTakeSource;
    current: boolean;
    createdAt: string;
    /** 产出该版本的任务模型标识（若能关联到任务）。 */
    model?: string;
};

export type DramaSegmentAdoptResult = {
    adopted: boolean;
    /** 把历史版本设为当前时为 true；采用画布视频时仍用 adopted。 */
    restored?: boolean;
    unchanged?: boolean;
    /** cascade 时重新排队的后续段数量。 */
    requeued: number;
    /** 制作暂停中：重新合成成片要等继续制作。 */
    paused: boolean;
    tailPending?: boolean;
    tailError?: string;
    videoError?: string;
    videoSeconds?: number;
    /** 后续段已排队，但恢复制作被拒（例如预算用完）。 */
    resumeError?: string;
};

/** 作品最近使用的精修画布；canvasId 为空表示还没有，由前端新建并关联。 */
export function getDramaCanvas(projectId: string, signal?: AbortSignal) {
    return http.get<{ canvasId: string; canvasCount: number }>(`${base(projectId)}/canvas`, { signal });
}

/** 为投送到画布的短剧媒体登记素材记录；同一资源只登记一次，返回资源到素材的对应关系。不存在或未就绪的资源不在结果里。 */
export function registerDramaCanvasAssets(projectId: string, resources: Array<{ resourceId: string; title?: string; category?: string }>) {
    return http.post<{ assets: Array<{ resourceId: string; assetId: string }> }>(`${base(projectId)}/canvas-assets`, { resources });
}

export function listDramaTakes(projectId: string, ownerId: string, kind: DramaTakeKind, signal?: AbortSignal) {
    return http.get<{ takes: DramaTake[]; currentResourceId: string }>(`${base(projectId)}/takes`, { params: { ownerId, kind }, signal });
}

/** 把画布视频采用为剧情段当前视频；默认只换本段，cascade 时后续已生成的段重新排队生成。 */
export function adoptDramaSegmentVideo(projectId: string, episodeId: string, segmentIndex: number, input: { resourceId: string; taskId?: string; cascade: boolean; expectedRevision?: number }) {
    return http.put<DramaSegmentAdoptResult>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/${segmentIndex}/video`, input, { timeout: 300_000 });
}

/** 把本段已有的视频版本设为当前播放版本；不新建版本、不级联后续段、不重新生成。 */
export function restoreDramaSegmentTake(projectId: string, episodeId: string, segmentIndex: number, input: { takeId: string; expectedRevision?: number }) {
    return http.put<DramaSegmentAdoptResult>(`${base(projectId)}/episodes/${encodeURIComponent(episodeId)}/segments/${segmentIndex}/current-take`, input, { timeout: 300_000 });
}
