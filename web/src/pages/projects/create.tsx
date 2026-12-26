import { useEffect, useMemo, useRef, useState, type DragEvent } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { App, Button, Checkbox, Input, InputNumber, Select, Switch } from "antd";
import { AlertTriangle, ArrowLeft, ArrowRight, BookOpenText, CheckCircle2, Cpu, FileUp, Play, ShieldCheck, Sparkles, UploadCloud } from "lucide-react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";

import { WorkspacePage } from "@/components/layout/workspace-page";
import { WorkspaceErrorState, WorkspaceLoadingState } from "@/components/layout/workspace-state";
import { DEFAULT_DRAMA_STYLE_ID, findDramaStyle } from "@/lib/drama/drama-styles";
import { analyzeNovel, EPISODE_GROUP_CHARS, EPISODE_SOURCE_CHARS, MAX_CHAPTER_WORDS, sourceChars, titleFromFileName, type NovelAnalysis } from "@/lib/drama/novel-parse";
import { analyzeStoryboardImport, readDramaSourceFile } from "@/lib/drama/storyboard-file";
import { defaultChapterSelection, groupChapterEpisodes } from "@/lib/drama/chapter-selection";
import { useRecommendedDramaSettingsPreset } from "@/lib/drama/platform-preset";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { ApiError } from "@/services/api/request";
import { linkCanvasToDrama } from "@/services/drama-canvas";
import { useUserStore } from "@/stores/use-user-store";
import { dramaChoiceKey, dramaResolutionAfterModelChange, dramaVideoOptionFits, dramaVideoRatioIssue, dramaVideoResolutionIssue, dramaVideoResolutionValue } from "@/lib/drama/model-choice";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import type { DramaRecommendedSettingsPreset } from "@/services/api/drama-settings-presets";
import {
    createDrama,
    estimateDrama,
    getDramaDraft,
    saveDramaDraft,
    type DramaAssetSettings,
    type DramaCapability,
    type DramaDraft,
    type DramaEpisodeMode,
    type DramaMediaMode,
    type DramaNovelDialogueMode,
    type DramaModels,
    type DramaReviewMode,
    type DramaSkillRef,
    type DramaSourceFormat,
    type DramaTextThinking,
    type DramaStoryboardSettings,
    type DramaVideoContinuity,
    type DramaSoundMode,
} from "@/services/api/drama";

import { EpisodeGroupField, formatCount, formatCredits, MEDIA_MODE_LABEL, NovelDialogueField, SOURCE_FORMAT_LABEL, SourceFormatPicker, VIDEO_CONTINUITY_LABEL } from "./drama-shared";
import { AssetSchemePicker, defaultAssetSettings, useAssetSchemes } from "./asset-scheme";
import { DramaModelPicker, useDramaModelCatalog } from "./drama-model-picker";
import { DramaAssetImageModels, DramaTextSteps, VideoResolutionField } from "./step-settings";
import { DramaSoundField, WorldNotesField } from "./drama-shared";
import { EpisodeDurationInput, StoryboardRules } from "./storyboard-rules";
import { DramaStylePicker } from "./style-picker";
import { ChapterPickList } from "./chapter-pick-list";
import "./drama.css";

const MAX_FILE_BYTES = 40 * 1024 * 1024;

/** 首次体验一键填入的短剧范例（按素材类型区分）。 */
const SAMPLE_SOURCES: Record<DramaSourceFormat, { name: string; text: string }> = {
    novel: {
        name: "退婚之夜",
        text: `第一章 退婚之夜

暴雨砸在萧府正厅的青瓦上，厅内烛火摇曳。

林晚一身玄色雨衣，推开雕花木门，雨水顺着衣角滴落在青石板上。她抬眼看向主位上神色冷淡的顾言，把一封烫金婚书轻轻推到桌案中央。

“顾公子，三年前的婚约，今日就此作罢。”林晚语气平静，指尖却微微发白。

顾言端起茶盏，连眼皮都没抬一下，轻笑一声：“林小姐想清楚了？走出这道门，林家在京城可就再无依靠。”

林晚没有退缩，反而上前一步，从袖中取出一枚裂纹玉佩拍在婚书之上。

“靠山会倒，但我手里的证据不会。”她声音压低，目光如刃，“明日早朝之前，顾家最好先把当年欠我父亲的账算清楚。”

茶盏啪地落在桌案上，滚烫的茶水溅湿了顾言的衣袖。他终于抬头，眼底闪过一丝真正的寒意。`,
    },
    script: {
        name: "退婚之夜",
        text: `第1集 退婚之夜

第1场 内景 萧府正厅 夜 雨
△暴雨声中，雕花木门被推开。林晚身披湿透的玄色雨衣大步走进，目光直视主位上的顾言。
△林晚将烫金婚书推到长桌中央。
林晚（平静克制）：顾公子，三年前的婚约，今日就此作罢。
△顾言端起青瓷茶盏轻抿一口，嘴角微扬。
顾言（轻蔑）：林小姐想清楚了？走出这道门，林家在京城可就再无依靠。
△林晚从袖中取出一枚带裂纹的古玉佩，重重拍在婚书上。
林晚（压低声音，眼神凌厉）：靠山会倒，但我手里的证据不会。明日早朝之前，顾家最好先把当年欠我父亲的账算清楚。
△茶盏重重顿在案上，茶水四溅。顾言猛然抬头，眼神骤冷。`,
    },
    storyboard: {
        name: "退婚之夜",
        text: `| 镜号 | 场景 | 角色 | 景别 | 运镜 | 画面 | 台词 | 时长 |
| 01 | 萧府正厅 | 林晚 | 全景 | 推 | 暴雨夜，林晚穿玄色雨衣推门而入，雨水滴落青石板 | | 3s |
| 02 | 萧府正厅 | 林晚 | 特写 | 固定 | 林晚白皙手指将烫金婚书推到桌案中央 | 林晚：顾公子，三年前的婚约，今日就此作罢。 | 4s |
| 03 | 萧府正厅 | 顾言 | 近景 | 摇 | 顾言低头拨弄茶盖，神色冷淡轻笑 | 顾言：走出这道门，林家可就再无依靠。 | 3.5s |
| 04 | 萧府正厅 | 林晚 | 近景 | 推 | 林晚将裂纹古玉佩拍在婚书上，目光如刃 | 林晚：靠山会倒，但我手里的证据不会。 | 4s |`,
    },
};

function detectLikelyFormat(text: string, current: DramaSourceFormat): DramaSourceFormat | null {
    const sample = text.trim();
    if (sample.length < 40) return null;
    const lines = sample.split(/\r?\n/).filter((line) => line.trim());
    const pipeLines = lines.filter((line) => (line.match(/\|/g) || []).length >= 3).length;
    const tabLines = lines.filter((line) => (line.match(/\t/g) || []).length >= 3).length;
    if ((pipeLines >= 2 || tabLines >= 2) && current !== "storyboard") return "storyboard";
    const sceneCue = lines.some((line) => /^第\s*[0-9一二三四五六七八九十]+\s*场/.test(line.trim())) || lines.filter((line) => line.trim().startsWith("△")).length >= 2;
    const colonDialogue = lines.filter((line) => /^[\u4e00-\u9fa5A-Za-z]{1,8}(?:[（(][^）)]{1,12}[）)])?[:：].+/.test(line.trim())).length;
    if ((sceneCue || colonDialogue >= 3) && current === "novel") return "script";
    return null;
}

/** 从画布“交给短剧自动制作”带来的预填内容；canvasId 是创建后要关联的原画布（已关联项目的画布不带）。 */
type DramaCreatePrefill = { name?: string; sourceFormat?: DramaSourceFormat; text: string; canvasId?: string };
const RATIOS = [
    { value: "9:16", label: "竖屏 9:16", w: 9, h: 16 },
    { value: "16:9", label: "横屏 16:9", w: 16, h: 9 },
    { value: "1:1", label: "方形 1:1", w: 12, h: 12 },
];
const LANGUAGES = ["中文普通话", "粤语", "英语", "日语"];
const PRODUCTION_ROUTES: { media: DramaMediaMode; review: DramaReviewMode; title: string; detail: string; start: string }[] = [
    { media: "manual", review: "every", title: "先做剧本", detail: "先按文本用量计费。看过分镜后，逐集决定何时生成视频。", start: "开始改编剧本与分镜" },
    { media: "auto", review: "sample", title: "先看样片", detail: "先制作第 1 集。确认画风、声音和节奏后，系统接着生成其余集。", start: "开始制作第 1 集样片" },
    { media: "auto", review: "auto", title: "自动制作", detail: "自动生成剧本、参考图和段视频，按实际用量计费。成片在本机剪辑导出。", start: "开始制作" },
];
const REVIEW_LABELS: Record<DramaReviewMode, string> = { every: "逐集审阅", sample: "确认首集样片", auto: "自动通过" };
const CAPABILITY_LABEL: Record<DramaCapability, string> = { text: "默认文本", image: "默认图片", video: "剧情段视频" };
const EPISODE_MODES: Array<{ value: DramaEpisodeMode; title: string; detail: string }> = [
    { value: "chapter", title: "按章分集", detail: "按章节顺序固定分集，默认每章一集，也可以每 2–12 章合成一集；可以只放第 1 集，之后在制作台追加。单章不超过 1.2 万字。" },
    { value: "auto", title: "整本导入，自动分集", detail: "由模型按剧情把章节规划成集（可合并或拆分章节），适合一次导入整本小说；章节多时耗时更长。" },
];

export default function DramaCreatePage() {
    const [searchParams] = useSearchParams();
    const draftId = searchParams.get("draft") || "";
    const userId = useUserStore((state) => state.user?.id);
    const recommendation = useRecommendedDramaSettingsPreset(!draftId);
    const draft = useQuery({ queryKey: ["drama-draft", userId, draftId], queryFn: ({ signal }) => getDramaDraft(draftId, signal), enabled: Boolean(draftId), staleTime: Infinity, gcTime: 0 });
    if (draftId && draft.data) return <DramaCreateForm key={`${userId}/draft/${draftId}`} draft={draft.data} />;
    if (!draftId && recommendation.data) return <DramaCreateForm key={`${userId}/new`} recommendation={recommendation.data} />;
    const source = draftId ? draft : recommendation;
    return (
        <WorkspacePage fluid scroll={false}>
            {source.isError ? (
                <WorkspaceErrorState title={draftId ? "草稿不可用" : "平台推荐方案暂时不可用"} description={source.error.message} actionLabel="重新读取" onRetry={() => void source.refetch()} />
            ) : (
                <WorkspaceLoadingState label={draftId ? "正在打开草稿" : "正在读取平台推荐方案"} />
            )}
        </WorkspacePage>
    );
}

function DramaCreateForm({ draft, recommendation }: { draft: DramaDraft; recommendation?: never } | { draft?: never; recommendation: DramaRecommendedSettingsPreset }) {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const canUseSkills = useSkillLibraryAccess();
    const initial = draft ? draft.settings : recommendation.settings;
    const fileInputRef = useRef<HTMLInputElement>(null);
    const [dragOver, setDragOver] = useState(false);
    const location = useLocation();
    const [searchParams] = useSearchParams();
    const shouldFocusPaste = searchParams.get("paste") === "1";
    const [pasteText, setPasteText] = useState("");
    const draftId = draft?.projectId;
    const [sourceText, setSourceText] = useState(draft?.form.sourceText ?? "");
    const [sourceFormat, setSourceFormat] = useState<DramaSourceFormat>(draft?.sourceFormat ?? "novel");
    const [passthrough, setPassthrough] = useState(draft ? Boolean(draft.settings.passthrough) : true);
    const strictImport = sourceFormat === "storyboard" && passthrough;
    const chapterLimit = strictImport ? MAX_CHAPTER_WORDS : EPISODE_SOURCE_CHARS;
    const [chapterMode, setChapterMode] = useState<DramaEpisodeMode>(initial.episodeMode ?? "chapter");
    const [novelDialogueMode, setNovelDialogueMode] = useState<DramaNovelDialogueMode>(initial.novelDialogueMode ?? "verbatim");
    const [groupSize, setGroupSize] = useState(initial.chaptersPerEpisode ?? 1);
    const episodeMode: DramaEpisodeMode = sourceFormat === "novel" ? chapterMode : "chapter";
    const perEpisode = episodeMode === "chapter";
    // 剧本与分镜每个标题就是一集；小说按章分集时可每 N 章合成一集。
    const chaptersPerEpisode = sourceFormat === "novel" && perEpisode ? groupSize : 1;
    const analysis = useMemo(() => (sourceText ? (strictImport || sourceText.startsWith('{"storyboardSheets":') ? analyzeStoryboardImport(sourceText) : analyzeNovel(sourceText, { perEpisode })) : null), [perEpisode, sourceText, strictImport]);
    // 选章跟随这一次的拆章结果：换素材或切换分集方式会重新拆章，选择回到默认（长篇只选前几章）。
    const [picked, setPicked] = useState<{ source: NovelAnalysis; chapters: Set<number> } | null>(() => (draft && analysis?.chapters.length === draft.chapterCount ? { source: analysis, chapters: new Set(draft.selectedChapters) } : null));
    const selection = useMemo(() => (analysis ? (picked?.source === analysis ? picked.chapters : defaultChapterSelection(analysis.chapters.length)) : new Set<number>()), [analysis, picked]);
    const selectedIndexes = useMemo(() => [...selection].filter((index) => analysis && index < analysis.chapters.length).sort((left, right) => left - right), [analysis, selection]);
    const selectedWords = useMemo(() => selectedIndexes.reduce((sum, index) => sum + (analysis?.chapters[index]?.words || 0), 0), [analysis, selectedIndexes]);
    const allSelected = Boolean(analysis) && selectedIndexes.length === analysis?.chapters.length;
    const episodeGroups = useMemo(
        () =>
            analysis && perEpisode
                ? groupChapterEpisodes(
                      selectedIndexes.map((index) => ({ position: index, chars: sourceChars(analysis.chapters[index].text) })),
                      chaptersPerEpisode,
                  )
                : [],
        [analysis, chaptersPerEpisode, perEpisode, selectedIndexes],
    );
    const oversizedGroup = !strictImport && episodeGroups.find((group) => group.chars > EPISODE_GROUP_CHARS);
    // 单章原文上限只约束选中的章节；预留章节加入制作时再检查。
    const longChapters = useMemo(() => (analysis && perEpisode ? analysis.chapters.flatMap((chapter, index) => (sourceChars(chapter.text) > chapterLimit ? [index] : [])) : []), [analysis, perEpisode, chapterLimit]);
    const longSelected = longChapters.filter((index) => selection.has(index)).length;
    const [name, setName] = useState(draft?.name ?? "");
    const [aspectRatio, setAspectRatio] = useState(draft?.settings.aspectRatio ?? "9:16");
    const [episodeSeconds, setEpisodeSeconds] = useState(initial.episodeSeconds);
    const [styleId, setStyleId] = useState(() => (draft?.form.styleId && findDramaStyle(draft.form.styleId) ? draft.form.styleId : DEFAULT_DRAMA_STYLE_ID));
    const [language, setLanguage] = useState(draft?.settings.language ?? LANGUAGES[0]);
    const [reviewMode, setReviewMode] = useState<DramaReviewMode>(initial.reviewMode);
    const [mediaMode, setMediaMode] = useState<DramaMediaMode>(initial.mediaMode);
    const [videoContinuity, setVideoContinuity] = useState<DramaVideoContinuity>(initial.videoContinuity ?? "scene_tail");
    const [soundMode, setSoundMode] = useState<DramaSoundMode>(initial.soundMode ?? "as_written");
    const [worldNotes, setWorldNotes] = useState(draft?.settings.worldNotes ?? "");
    const [storyboard, setStoryboard] = useState<DramaStoryboardSettings>(initial.storyboard);
    const [promptSkill, setPromptSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.promptSkill : undefined);
    const [bibleSkill, setBibleSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.bibleSkill : undefined);
    const [planSkill, setPlanSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? draft?.settings.planSkill : undefined);
    const [scriptSkill, setScriptSkill] = useState<DramaSkillRef | undefined>(canUseSkills ? initial.scriptSkill : undefined);
    const [textThinking, setTextThinking] = useState<DramaTextThinking>(draft?.settings.textThinking ?? {});
    const [videoResolution, setVideoResolution] = useState<string | undefined>(draft?.settings.videoResolution);
    const [autoFallbackModel, setAutoFallbackModel] = useState<boolean>(draft ? Boolean(draft.settings.autoFallbackModel) : true);
    const [autoSafeRewrite, setAutoSafeRewrite] = useState<boolean>(draft ? Boolean(draft.settings.autoSafeRewrite) : true);
    const [strictCastReferences, setStrictCastReferences] = useState<boolean>(Boolean(draft?.settings.strictCastReferences));
    const [keyframeFirst, setKeyframeFirst] = useState<boolean>(Boolean(draft?.settings.keyframeFirst));
    const [models, setModels] = useState<Partial<DramaModels>>(draft?.settings.models ?? {});
    const [budgetCredits, setBudgetCredits] = useState<number | null>(draft ? draft.budgetMicrocredits / 1_000_000 : null);
    const assetCatalog = useAssetSchemes();
    const [assetDraft, setAssetDraft] = useState<DramaAssetSettings | undefined>(draft?.settings.assets);
    const assets = assetDraft || defaultAssetSettings(assetCatalog.data);
    const [previewIndex, setPreviewIndex] = useState(0);

    const style = findDramaStyle(styleId);
    const catalogQuery = useDramaModelCatalog();
    const resolvedModels = useMemo<DramaModels | undefined>(() => {
        const catalog = catalogQuery.data;
        if (!catalog) return undefined;
        const { defaults } = catalog;
        // 没手动选视频模型时按当前画幅与衔接方式挑：目录默认值给不出就换第一个给得出的，都不行留空并说明原因。
        // 分辨率不参与挑选：先选模型，模型给不出旧分辨率时按模型默认出片。
        const videoOptions = catalog.options.video || [];
        const fitting = videoOptions.filter((option) => dramaVideoOptionFits(option, aspectRatio, videoContinuity));
        const video = models.video || fitting.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(defaults.video))?.choice || fitting[0]?.choice || {};
        return { ...models, text: models.text || defaults.text, image: models.image || defaults.image, video };
    }, [aspectRatio, catalogQuery.data, models, videoContinuity]);
    const videoOption = catalogQuery.data?.options.video?.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(resolvedModels?.video));
    // 角色参考图用单独指定的模型，没有就用默认图片模型；参考图方案按它检查角色画幅。
    const characterImage = dramaChoiceKey(resolvedModels?.characterImage) ? resolvedModels?.characterImage : resolvedModels?.image;
    const imageOption = catalogQuery.data?.options.image?.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(characterImage));
    const videoResolutionProblem = dramaVideoResolutionIssue(videoOption, videoResolution);
    // 目录已加载时把旧项目里模型给不出的分辨率换成模型默认，报价与提交用同一个有效值。
    const effectiveVideoResolution = videoResolution && catalogQuery.data ? dramaVideoResolutionValue(videoOption, videoResolution) || undefined : videoResolution;
    const missingCapabilities = (Object.keys(CAPABILITY_LABEL) as DramaCapability[]).filter((capability) => catalogQuery.data && !dramaChoiceKey(resolvedModels?.[capability]));
    // 目录里有视频模型、但没有一个能按当前画幅与衔接方式出片：说清原因，不笼统说“没有可用模型”。
    const noFittingVideo = missingCapabilities.includes("video") && Boolean(catalogQuery.data?.options.video?.length);
    const unavailableCapabilities = missingCapabilities.filter((capability) => !(capability === "video" && noFittingVideo));
    const videoRatioProblem = dramaVideoRatioIssue(videoOption, aspectRatio);
    // 服务端只在支持图生视频时下发 tailFrameChain，缺省即不支持。
    const tailFrameProblem = videoContinuity !== "parallel" && Boolean(videoOption) && !videoOption?.tailFrameChain;
    const settings = {
        aspectRatio,
        episodeSeconds,
        stylePrompt: style?.prompt || "",
        styleName: style?.name || "",
        language,
        reviewMode,
        mediaMode,
        videoContinuity,
        soundMode,
        worldNotes,
        storyboard,
        promptSkill,
        bibleSkill,
        planSkill,
        scriptSkill,
        novelDialogueMode,
        ...(Object.keys(textThinking).length ? { textThinking } : {}),
        ...(effectiveVideoResolution ? { videoResolution: effectiveVideoResolution } : {}),
        concurrency: draft?.settings.concurrency ?? 4,
        referenceLimit: draft?.settings.referenceLimit ?? 9,
        mediaRetries: draft?.settings.mediaRetries ?? 3,
        confirmBatch: draft?.settings.confirmBatch,
        confirmDelete: draft?.settings.confirmDelete,
        imageConcurrency: draft?.settings.imageConcurrency,
        videoConcurrency: draft?.settings.videoConcurrency,
        passthrough,
        autoFallbackModel,
        autoSafeRewrite,
        strictCastReferences,
        keyframeFirst,
        models: resolvedModels,
        episodeMode,
        chaptersPerEpisode,
        ...(assets ? { assets } : {}),
    };
    const estimateQuery = useQuery({
        queryKey: [
            "drama-estimate",
            selectedIndexes.length,
            selectedWords,
            episodeMode,
            chaptersPerEpisode,
            episodeSeconds,
            aspectRatio,
            videoContinuity,
            soundMode,
            JSON.stringify(storyboard),
            [assets?.resolution, assets?.propResolution, assets?.sceneResolution, assets?.characterRatio].join("|"),
            effectiveVideoResolution || "",
            JSON.stringify(resolvedModels || {}),
        ],
        queryFn: ({ signal }) => estimateDrama({ chapterCount: selectedIndexes.length, wordCount: selectedWords, settings, episodeMode }, signal),
        enabled: Boolean(analysis && resolvedModels && selectedIndexes.length),
        staleTime: 30_000,
    });
    const estimate = estimateQuery.data;
    useEffect(() => {
        if (estimate && budgetCredits === null && estimate.maxMicrocredits > 0) setBudgetCredits(Math.ceil(estimate.maxMicrocredits / 1_000_000));
    }, [estimate, budgetCredits]);

    const loadText = (text: string, fileName?: string) => {
        const result = strictImport || /\.(xlsx|csv|tsv|json)$/i.test(fileName || "") ? analyzeStoryboardImport(text) : analyzeNovel(text, { perEpisode });
        if (!result.chapters.length) {
            message.error("没有读取到正文，请检查文件内容");
            return;
        }
        setSourceText(text);
        setBudgetCredits(null);
        if (fileName && !name) setName(titleFromFileName(fileName));
        if (!fileName && !name) setName(result.chapters[0]?.title.slice(0, 20) || "未命名短剧");
    };
    const loadFile = async (file: File) => {
        if (!/\.(txt|md|markdown|xlsx|csv|tsv|json)$/i.test(file.name)) {
            message.warning("支持 TXT、Markdown、Excel (.xlsx)、CSV、TSV 或分镜 JSON");
            return;
        }
        if (file.size > MAX_FILE_BYTES) {
            message.warning("文件超过 40MB，请拆分后上传");
            return;
        }
        try {
            const text = await readDramaSourceFile(file);
            if (/\.(xlsx|csv|tsv|json)$/i.test(file.name)) {
                setSourceFormat("storyboard");
                setPassthrough(true);
            }
            loadText(text, file.name);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "文件读取失败");
        }
    };
    const routeState = location.state as { file?: File; prefill?: DramaCreatePrefill } | null;
    const handedFile = routeState?.file;
    const prefill = routeState?.prefill;
    const handedRef = useRef(false);
    // 画布分镜带过来的原画布：作品创建后关联过去，成为它的精修画布。
    const linkCanvasRef = useRef<string | undefined>(undefined);
    useEffect(() => {
        if (handedRef.current || (!handedFile && !prefill?.text)) return;
        handedRef.current = true;
        if (handedFile) void loadFile(handedFile);
        else if (prefill) {
            if (prefill.sourceFormat) setSourceFormat(prefill.sourceFormat);
            loadText(prefill.text);
            // loadText 在没有名称时会取首章标题，这里在它之后设置，以画布带来的名称为准。
            if (prefill.name?.trim()) setName(prefill.name.trim().slice(0, 80));
            linkCanvasRef.current = prefill.canvasId;
        }
        // 文件与预填内容只用于首次进入，清掉路由状态避免刷新或返回时重复解析。
        navigate(".", { replace: true, state: null });
    }, [handedFile, prefill]); // eslint-disable-line react-hooks/exhaustive-deps
    const onDrop = (event: DragEvent<HTMLDivElement>) => {
        event.preventDefault();
        setDragOver(false);
        const file = event.dataTransfer.files?.[0];
        if (file) void loadFile(file);
    };

    // start=false 保存为草稿（status=draft），连同原始正文与画风一起保存，之后从作品列表回到这里继续编辑。
    const create = useMutation({
        mutationFn: (start: boolean) => {
            const input = {
                name: name.trim(),
                chapters: analysis!.chapters.map((chapter) => ({ title: chapter.title, text: chapter.text })),
                settings: { ...settings, models: resolvedModels },
                budgetMicrocredits: Math.max(0, Math.round((budgetCredits || 0) * 1_000_000)),
                start,
                sourceFormat,
                episodeMode,
                // 没选中的章节照常上传，保存为预留章节，之后在制作台加入。
                ...(allSelected ? {} : { selectedChapters: selectedIndexes }),
                ...(start ? {} : { draft: { sourceText, styleId } }),
            };
            return draftId ? saveDramaDraft(draftId, input) : createDrama(input);
        },
        onSuccess: async (summary, start) => {
            const canvasId = linkCanvasRef.current;
            if (canvasId) {
                linkCanvasRef.current = undefined;
                const { warning } = await linkCanvasToDrama(canvasId, summary.project.id);
                if (warning) message.warning(warning);
            }
            if (start) {
                navigate(`/projects/${summary.project.id}`, { replace: true });
                return;
            }
            message.success("已保存为草稿，可在作品列表里继续编辑");
            // 新建的草稿换成草稿地址，再次保存时替换同一个草稿而不是再建一个。
            if (!draftId) {
                navigate(`/projects/new?draft=${encodeURIComponent(summary.project.id)}`, { replace: true });
            }
        },
        onError: (error) => message.error(error instanceof ApiError || error instanceof Error ? error.message : "创建失败"),
    });
    const tooLong = longSelected > 0 || Boolean(oversizedGroup);
    // 草稿不要求模型齐全（服务端只在开工时检查），但画幅与续接方式仍会被服务端校验；分辨率给不出时按模型默认。
    const canSaveDraft = Boolean(analysis && selectedIndexes.length && name.trim() && resolvedModels && !videoRatioProblem && !tailFrameProblem && !tooLong && !create.isPending);
    const canStart = canSaveDraft && missingCapabilities.length === 0;
    const productionRoute = PRODUCTION_ROUTES.find((route) => route.media === mediaMode && route.review === reviewMode);
    const reservedCount = analysis ? analysis.chapters.length - selectedIndexes.length : 0;
    // 超长章节的提示按选择拆开：选中的必须拆开才能开工，没选中的只提醒加入制作前要拆。
    const issues = useMemo(() => {
        if (!analysis) return [];
        const list: Array<{ key: string; message: string; blocking: boolean }> = analysis.issues.filter((issue) => issue.kind !== "too_long").map((issue) => ({ key: issue.kind, message: issue.message, blocking: false }));
        const limit = `${chapterLimit / 10_000} 万字`;
        if (longSelected) list.push({ key: "too_long_selected", message: `选中的 ${longSelected} ${perEpisode && chaptersPerEpisode === 1 ? "集" : "章"}原文超过 ${limit}，请用“第 N 集”标题拆开，或先取消选中`, blocking: true });
        const longReserved = longChapters.length - longSelected;
        if (longReserved) list.push({ key: "too_long_reserved", message: `另有 ${longReserved} 章原文超过 ${limit}，暂未选中；加入制作前需要拆开`, blocking: false });
        return list;
    }, [analysis, chaptersPerEpisode, longChapters.length, longSelected, perEpisode, chapterLimit]);
    const chapterItems = useMemo(
        () =>
            (analysis?.chapters || []).map((chapter, index) => ({
                key: `${index}-${chapter.title}`,
                title: chapter.title,
                words: chapter.words,
                warn: perEpisode ? sourceChars(chapter.text) > EPISODE_SOURCE_CHARS : chapter.words < 200,
            })),
        [analysis, perEpisode],
    );

    const previewChapter = analysis?.chapters[previewIndex];
    const reset = () => {
        setSourceText("");
        setPasteText("");
        setName("");
        setPreviewIndex(0);
        setPicked(null);
    };

    const livePreview = useMemo(() => {
        const trimmed = pasteText.trim();
        if (!trimmed) return null;
        return strictImport || trimmed.startsWith('{"storyboardSheets":') ? analyzeStoryboardImport(trimmed) : analyzeNovel(trimmed, { perEpisode });
    }, [pasteText, perEpisode, strictImport]);
    const suggestedFormat = useMemo(() => detectLikelyFormat(pasteText, sourceFormat), [pasteText, sourceFormat]);
    const liveLongCount = useMemo(() => (livePreview && perEpisode ? livePreview.chapters.filter((ch) => sourceChars(ch.text) > chapterLimit).length : 0), [livePreview, perEpisode, chapterLimit]);

    if (!analysis) {
        const formatMeta = SOURCE_FORMAT_LABEL[sourceFormat];
        const liveChars = sourceChars(pasteText);
        const steps = [
            { title: sourceFormat === "storyboard" ? "导入分镜" : "导入故事", detail: "粘贴正文或拖入本地文件，自动识别章节" },
            { title: "角色与场景定妆", detail: "提取人物、造型、道具与场景锚点" },
            { title: strictImport ? "采用原表分段" : sourceFormat === "novel" ? "改编分镜与台词" : "拆镜与提示词", detail: "按视频模型上限编排镜头与提示词" },
            { title: "批量生成视频", detail: "异常自动修复重试，支持备用模型护航" },
            { title: "剪辑成片", detail: "本机精剪、字幕预设与一键音画精修" },
        ];
        return (
            <WorkspacePage fluid scroll={false} className="drama-create-page">
                <div
                    className={`drama-root drama-import-workbench ${dragOver ? "is-over" : ""}`}
                    onDragOver={(event) => {
                        event.preventDefault();
                        setDragOver(true);
                    }}
                    onDragLeave={(event) => {
                        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragOver(false);
                    }}
                    onDrop={onDrop}
                >
                    {dragOver && (
                        <div className="drama-import-drop-overlay" aria-hidden>
                            <UploadCloud className="size-9" />
                            <strong>松开即可导入文件</strong>
                            <span>支持 TXT、Markdown、Excel (.xlsx)、CSV、TSV 或分镜 JSON（≤40MB）</span>
                        </div>
                    )}

                    <header className="drama-import-topbar">
                        <div className="drama-import-topbar-left">
                            <Link to="/projects">
                                <Button type="text" shape="circle" icon={<ArrowLeft className="size-4" />} aria-label="返回作品列表" />
                            </Link>
                            <h1>新建短剧</h1>
                            {recommendation && <span className="drama-step-note">平台推荐 · {recommendation.name}</span>}
                        </div>

                        <div className="drama-import-topbar-center">
                            <div className="drama-import-tabs" role="tablist" aria-label="素材类型">
                                {(Object.keys(SOURCE_FORMAT_LABEL) as DramaSourceFormat[]).map((format) => (
                                    <button key={format} type="button" role="tab" aria-selected={sourceFormat === format} className="drama-import-tab" onClick={() => setSourceFormat(format)}>
                                        {SOURCE_FORMAT_LABEL[format].title}
                                    </button>
                                ))}
                            </div>
                            {sourceFormat === "storyboard" && (
                                <Checkbox className="drama-import-passthrough" checked={passthrough} onChange={(event) => setPassthrough(event.target.checked)}>
                                    直通保真导入
                                </Checkbox>
                            )}
                        </div>

                        <div className="drama-import-topbar-right">
                            <Button
                                size="middle"
                                type="text"
                                icon={<Sparkles className="size-4" />}
                                onClick={() => {
                                    const sample = SAMPLE_SOURCES[sourceFormat];
                                    setPasteText(sample.text);
                                    if (!name) setName(sample.name);
                                }}
                            >
                                填入示例
                            </Button>
                            <Button size="middle" icon={<FileUp className="size-4" />} onClick={() => fileInputRef.current?.click()}>
                                上传文件
                            </Button>
                            <Button type="primary" size="middle" disabled={!pasteText.trim()} icon={<ArrowRight className="size-4" />} iconPosition="end" onClick={() => loadText(pasteText)}>
                                下一步：配置制作
                            </Button>
                        </div>
                    </header>

                    <div className="drama-import-workspace">
                        <section className="drama-import-main" aria-label="故事正文编辑区">
                            <div className="drama-import-editor-wrap">
                                <Input.TextArea
                                    autoFocus={shouldFocusPaste}
                                    variant="borderless"
                                    className="drama-import-textarea thin-scrollbar"
                                    value={pasteText}
                                    onChange={(event) => setPasteText(event.target.value)}
                                    onKeyDown={(event) => {
                                        if ((event.metaKey || event.ctrlKey) && event.key === "Enter" && pasteText.trim()) {
                                            event.preventDefault();
                                            loadText(pasteText);
                                        }
                                    }}
                                    placeholder={`${formatMeta.placeholder}\n\n· 包含「第一章 / 第1集 / Chapter 1」等标题时会自动拆章\n· 可以只放第 1 集试拍，之后在制作台逐集追加\n· 也可直接将 TXT / Markdown / Excel / CSV 文件拖到页面任意位置`}
                                />
                            </div>
                            <footer className="drama-import-statusbar">
                                <span className="drama-import-foot-meta">{liveChars > 0 ? `已输入 ${formatCount(liveChars)} 字 · 按 ⌘/Ctrl + Enter 进入下一步` : "支持 GBK / UTF-8 编码；表格类分镜可直接导入不经过大模型"}</span>
                                <div className="drama-import-foot-actions">
                                    {pasteText.trim() && (
                                        <Button size="small" type="text" onClick={() => setPasteText("")}>
                                            清空内容
                                        </Button>
                                    )}
                                    <Button type="primary" size="small" disabled={!pasteText.trim()} icon={<ArrowRight className="size-3.5" />} iconPosition="end" onClick={() => loadText(pasteText)}>
                                        下一步
                                    </Button>
                                </div>
                            </footer>
                        </section>

                        <aside className="drama-import-sidebar thin-scrollbar" aria-label="识别预览与制作说明">
                            {livePreview ? (
                                <div className="drama-import-summary">
                                    <div className="drama-import-summary-head">
                                        <strong>实时识别结果</strong>
                                        <span>{formatMeta.title}</span>
                                    </div>
                                    <div className="drama-import-kpis">
                                        <div>
                                            <b>{formatCount(livePreview.chapters.length)}</b>
                                            <span>{perEpisode ? "已识别章/集" : "章节"}</span>
                                        </div>
                                        <div>
                                            <b>{formatCount(liveChars)}</b>
                                            <span>总字数</span>
                                        </div>
                                    </div>
                                    {suggestedFormat && (
                                        <div className="drama-import-hint">
                                            <span>内容看起来像「{SOURCE_FORMAT_LABEL[suggestedFormat].title}」，切换后可更精准保留结构。</span>
                                            <Button
                                                size="small"
                                                type="link"
                                                className="!h-auto !px-0"
                                                onClick={() => {
                                                    setSourceFormat(suggestedFormat);
                                                    if (suggestedFormat === "storyboard") setPassthrough(true);
                                                }}
                                            >
                                                切换为{SOURCE_FORMAT_LABEL[suggestedFormat].title}
                                            </Button>
                                        </div>
                                    )}
                                    {liveLongCount > 0 && (
                                        <div className="drama-import-warn" role="status">
                                            <AlertTriangle className="size-3.5 shrink-0" />
                                            <span>
                                                有 {liveLongCount} 章超过 {chapterLimit / 10_000} 万字，建议加「第 N 集」标题拆开。
                                            </span>
                                        </div>
                                    )}
                                    <div className="drama-import-chapter-list">
                                        {livePreview.chapters.slice(0, 24).map((chapter, idx) => {
                                            const over = perEpisode && sourceChars(chapter.text) > chapterLimit;
                                            return (
                                                <div key={`${idx}-${chapter.title}`} className={`drama-import-chapter-item ${over ? "is-warn" : ""}`}>
                                                    <span className="drama-import-chapter-num">{String(idx + 1).padStart(2, "0")}</span>
                                                    <span className="drama-import-chapter-title" title={chapter.title}>
                                                        {chapter.title}
                                                    </span>
                                                    <small>{formatCount(chapter.words)}字</small>
                                                </div>
                                            );
                                        })}
                                        {livePreview.chapters.length > 24 && <div className="drama-import-chapter-more">还有 {livePreview.chapters.length - 24} 章，下一步可逐章勾选</div>}
                                    </div>
                                </div>
                            ) : (
                                <div className="drama-import-guide">
                                    <button type="button" className="drama-import-file-box" onClick={() => fileInputRef.current?.click()}>
                                        <UploadCloud className="size-6" />
                                        <strong>拖入或点击选择{formatMeta.title}文件</strong>
                                        <span>TXT / MD / XLSX / CSV / JSON · ≤40MB</span>
                                    </button>
                                    <div className="drama-import-guide-card">
                                        <div className="drama-import-guide-head">
                                            <BookOpenText className="size-4 text-[var(--workspace-accent)]" />
                                            <strong>{formatMeta.title}说明</strong>
                                        </div>
                                        <p className="drama-import-guide-desc">{formatMeta.detail}</p>
                                        <ul>
                                            {formatMeta.guide.map((line) => (
                                                <li key={line}>
                                                    <CheckCircle2 className="size-3.5 shrink-0" />
                                                    <span>{line}</span>
                                                </li>
                                            ))}
                                        </ul>
                                    </div>
                                </div>
                            )}

                            <div className="drama-import-roadmap">
                                <span className="drama-eyebrow">制作流水线</span>
                                <ol className="drama-import-roadmap-list" aria-label="制作流程">
                                    {steps.map((step, index) => (
                                        <li key={step.title} className={index === 0 ? "is-current" : ""}>
                                            <b>{index + 1}</b>
                                            <div>
                                                <strong>{step.title}</strong>
                                                <small>{step.detail}</small>
                                            </div>
                                        </li>
                                    ))}
                                </ol>
                            </div>
                        </aside>
                    </div>

                    <input
                        ref={fileInputRef}
                        type="file"
                        accept=".txt,.md,.markdown,.csv,.tsv,.xlsx,.json,text/plain,text/markdown"
                        className="hidden"
                        onChange={(event) => {
                            const file = event.target.files?.[0];
                            if (file) void loadFile(file);
                            event.target.value = "";
                        }}
                    />
                </div>
            </WorkspacePage>
        );
    }

    return (
        <WorkspacePage fluid scroll={false} className="drama-create-page">
            <div className="drama-root drama-compose">
                {/* 左：小说目录 */}
                <aside className="drama-compose-novel">
                    <header className="drama-compose-head">
                        <Link to="/projects">
                            <Button type="text" shape="circle" icon={<ArrowLeft className="size-4" />} aria-label="返回作品列表" />
                        </Link>
                        <h1>{draftId ? "编辑草稿" : "新建短剧"}</h1>
                        <Button size="small" type="text" className="!ml-auto" onClick={reset}>
                            换素材
                        </Button>
                    </header>
                    <div className="drama-stats">
                        <div className="drama-stat">
                            <div className="drama-stat-value">
                                {formatCount(selectedIndexes.length)}
                                {reservedCount ? <small className="drama-stat-total"> / {formatCount(analysis.chapters.length)}</small> : null}
                            </div>
                            <div className="drama-stat-label">{perEpisode ? "选中段落" : "选中章节"}</div>
                        </div>
                        <div className="drama-stat">
                            <div className="drama-stat-value">{formatCount(selectedWords)}</div>
                            <div className="drama-stat-label">字</div>
                        </div>
                        <div className="drama-stat">
                            <div className="drama-stat-value">{estimate && selectedIndexes.length ? `≈${estimate.episodes}` : "—"}</div>
                            <div className="drama-stat-label">集</div>
                        </div>
                    </div>
                    {issues.length ? (
                        <div className="drama-issues">
                            {issues.map((issue) => (
                                <div key={issue.key} className={`drama-issue ${issue.blocking ? "is-blocking" : ""}`} role={issue.blocking ? "alert" : undefined}>
                                    <AlertTriangle className="size-3.5" />
                                    {issue.message}
                                </div>
                            ))}
                        </div>
                    ) : null}
                    <ChapterPickList items={chapterItems} selected={selection} onChange={(next) => setPicked({ source: analysis, chapters: next })} previewIndex={previewIndex} onPreview={setPreviewIndex} />
                    <p className="drama-chapter-pick-note">
                        {reservedCount ? `只改编选中的章节，资产也只从这些章节提取；其余 ${formatCount(reservedCount)} 章原文会一起保存，之后在制作台“原著章节”里继续加入。` : "全部章节都会加入制作。长篇可以先只选前几章，确认效果后再在制作台继续加入。"}
                    </p>
                </aside>

                {/* 中：风格与审阅，下方原文预览 */}
                <main className="drama-compose-main thin-scrollbar">
                    <section aria-label="制作路线">
                        <div className="drama-section-title">
                            <h2>制作路线</h2>
                            {recommendation && <span>起始方案：{recommendation.name}（平台推荐）</span>}
                        </div>
                        <div className="drama-review-modes" role="group" aria-label="选择制作路线">
                            {PRODUCTION_ROUTES.map((route) => (
                                <button
                                    key={route.title}
                                    type="button"
                                    className="drama-review-mode"
                                    aria-pressed={route === productionRoute}
                                    onClick={() => {
                                        setMediaMode(route.media);
                                        setReviewMode(route.review);
                                    }}
                                >
                                    <span className="drama-radio" aria-hidden />
                                    <span>
                                        <strong>{route.title}</strong>
                                        <span>{route.detail}</span>
                                    </span>
                                </button>
                            ))}
                        </div>
                        <details className="drama-route-options">
                            <summary>自定义生成与审阅{!productionRoute && ` · ${REVIEW_LABELS[reviewMode]}`}</summary>
                            <div className="grid gap-2 sm:grid-cols-2">
                                <label>
                                    媒体生成
                                    <Select
                                        className="w-full"
                                        aria-label="媒体生成"
                                        value={mediaMode}
                                        onChange={setMediaMode}
                                        options={(Object.keys(MEDIA_MODE_LABEL) as DramaMediaMode[]).map((value) => ({ value, label: value === "manual" ? "手动放行" : "自动生成" }))}
                                    />
                                </label>
                                <label>
                                    审阅方式
                                    <Select className="w-full" aria-label="审阅方式" value={reviewMode} onChange={setReviewMode} options={(Object.keys(REVIEW_LABELS) as DramaReviewMode[]).map((value) => ({ value, label: REVIEW_LABELS[value] }))} />
                                </label>
                            </div>
                        </details>
                    </section>
                    <section>
                        <div className="drama-section-title">
                            <h2>素材与分集</h2>
                            <span>{sourceFormat === "novel" ? "选择章节组织和对白处理方式" : "剧本与分镜每个标题就是一集，台词逐字保留"}</span>
                        </div>
                        <div className="grid gap-3">
                            <SourceFormatPicker value={sourceFormat} onChange={setSourceFormat} row />
                            {sourceFormat === "storyboard" && (
                                <label className="drama-import-toggle">
                                    <input type="checkbox" checked={passthrough} onChange={(event) => setPassthrough(event.target.checked)} />
                                    直通保真导入
                                </label>
                            )}
                            {sourceFormat === "novel" && <NovelDialogueField value={novelDialogueMode} onChange={setNovelDialogueMode} />}
                            {sourceFormat === "novel" ? (
                                <div className="drama-media-modes is-row is-two" role="radiogroup" aria-label="分集方式">
                                    {EPISODE_MODES.map((mode) => (
                                        <button key={mode.value} type="button" role="radio" aria-checked={chapterMode === mode.value} className="drama-media-mode" onClick={() => setChapterMode(mode.value)}>
                                            <span className="drama-radio" />
                                            <span>
                                                <strong>
                                                    {mode.title}
                                                    {mode.value === "chapter" ? <em>推荐</em> : null}
                                                </strong>
                                                <span>{mode.detail}</span>
                                            </span>
                                        </button>
                                    ))}
                                </div>
                            ) : null}
                            {sourceFormat === "novel" && perEpisode ? (
                                <EpisodeGroupField
                                    value={groupSize}
                                    onChange={setGroupSize}
                                    chapterCount={analysis.chapters.length}
                                    error={oversizedGroup ? `${oversizedGroup.label}合计 ${formatCount(oversizedGroup.chars)} 字，每集原文不超过 ${formatCount(EPISODE_GROUP_CHARS)} 字，请减少每集章数` : undefined}
                                />
                            ) : null}
                        </div>
                    </section>
                    <DramaStylePicker value={styleId} onChange={setStyleId} disabled={create.isPending} />
                    <section>
                        <div className="drama-section-title">
                            <h2>文字步骤</h2>
                            <span>每一步可以单独设置思考意图、文本模型和写作技能；思考档位按实际使用模型归一</span>
                        </div>
                        <DramaTextSteps
                            models={resolvedModels}
                            onModelsChange={(patch) => setModels((current) => ({ ...current, ...patch }))}
                            skills={{ bible: bibleSkill, plan: planSkill, script: scriptSkill, prompt: promptSkill }}
                            onSkillChange={(step, value) => ({ bible: setBibleSkill, plan: setPlanSkill, script: setScriptSkill, prompt: setPromptSkill })[step](value)}
                            onDirectorPreset={(preset) => {
                                setBibleSkill(preset.bible);
                                setPlanSkill(preset.plan);
                                setScriptSkill(preset.script);
                                setPromptSkill(preset.prompt);
                            }}
                            textThinking={textThinking}
                            onThinkingChange={(step, level) => setTextThinking((current) => ({ ...current, [step]: level === "auto" ? undefined : level }))}
                        />
                    </section>
                    <section>
                        <div className="drama-section-title">
                            <h2>参考图</h2>
                            <span>参考图是每个镜头保持人物一致的锚点；角色、道具、场景可以用不同的图片模型与分辨率，开工后也能在设置里改</span>
                        </div>
                        <div className="grid gap-3">
                            <DramaAssetImageModels
                                models={resolvedModels}
                                onModelsChange={(patch) => setModels((current) => ({ ...current, ...patch }))}
                                resolutions={assets ? { resolution: assets.resolution, propResolution: assets.propResolution, sceneResolution: assets.sceneResolution } : undefined}
                                onResolutionChange={(field, value) => {
                                    if (assets) setAssetDraft({ ...assets, [field]: value });
                                }}
                            />
                            <AssetSchemePicker value={assets} onChange={setAssetDraft} sample={{ style: style?.prompt || "", characterName: "主角", sceneName: "主场景" }} layout="compact" imageModel={imageOption} />
                        </div>
                    </section>
                    <section>
                        <div className="drama-section-title">
                            <h2>分镜规则</h2>
                            <span>决定剧情段多长、段内镜头节奏、台词密度、表演与运镜</span>
                        </div>
                        <StoryboardRules
                            value={storyboard}
                            onChange={setStoryboard}
                            episodeSeconds={episodeSeconds}
                            maxVideoSeconds={videoOption?.maxVideoSeconds}
                            videoDuration={videoOption?.videoDuration}
                            videoModelLabel={resolvedModels?.video?.label}
                        />
                    </section>
                    {previewChapter ? (
                        <section className="drama-compose-preview">
                            <div className="drama-section-title">
                                <h2>{previewChapter.title}</h2>
                                <span>原文预览 · {formatCount(previewChapter.words)} 字</span>
                            </div>
                            <div className="drama-compose-text thin-scrollbar">
                                {previewChapter.text.slice(0, 6000)}
                                {previewChapter.text.length > 6000 ? "……" : ""}
                            </div>
                        </section>
                    ) : null}
                </main>

                {/* 右：作品设置与启动 */}
                <aside className="drama-compose-side">
                    <div className="drama-compose-side-scroll thin-scrollbar">
                        <label className="block">
                            <div className="drama-option-label">作品名称</div>
                            <Input size="large" value={name} maxLength={80} onChange={(event) => setName(event.target.value)} placeholder="作品名称" />
                        </label>
                        <div>
                            <div className="drama-option-label">画幅</div>
                            <div className="drama-ratio-group" role="group" aria-label="画幅">
                                {RATIOS.map((ratio) => (
                                    <button key={ratio.value} type="button" className="drama-ratio" aria-pressed={aspectRatio === ratio.value} onClick={() => setAspectRatio(ratio.value)}>
                                        <span className="drama-ratio-shape" style={{ width: ratio.w, height: ratio.h }} />
                                        {ratio.label}
                                    </button>
                                ))}
                            </div>
                        </div>
                        <div className="grid grid-cols-2 gap-3">
                            <div className="block">
                                <div className="drama-option-label">单集时长</div>
                                <EpisodeDurationInput creationDraft value={episodeSeconds} onChange={setEpisodeSeconds} />
                            </div>
                            <label className="block">
                                <div className="drama-option-label">对白语言</div>
                                <Select className="w-full" value={language} onChange={setLanguage} options={LANGUAGES.map((value) => ({ value, label: value }))} />
                            </label>
                        </div>
                        <div>
                            <WorldNotesField value={worldNotes} onChange={setWorldNotes} />
                            <DramaSoundField value={soundMode} onChange={setSoundMode} supported={videoOption?.generateAudio} />
                            <div className="drama-option-label">段落衔接</div>
                            <div className="drama-media-modes" role="radiogroup" aria-label="段落衔接">
                                {(Object.keys(VIDEO_CONTINUITY_LABEL) as DramaVideoContinuity[]).map((mode) => (
                                    <button key={mode} type="button" role="radio" aria-checked={videoContinuity === mode} className="drama-media-mode" onClick={() => setVideoContinuity(mode)}>
                                        <span className="drama-radio" />
                                        <span>
                                            <strong>{VIDEO_CONTINUITY_LABEL[mode].title}</strong>
                                            <span>{VIDEO_CONTINUITY_LABEL[mode].detail}</span>
                                        </span>
                                    </button>
                                ))}
                            </div>
                            {tailFrameProblem ? (
                                <p className="drama-cfg-note" role="alert">
                                    当前视频模型不支持图生视频，无法尾帧续接；请改用并行出片或换模型。
                                </p>
                            ) : null}
                        </div>
                        <section className="drama-compose-models" aria-label="制作模型">
                            <div className="drama-compose-models-head">
                                <Cpu className="size-4 text-[var(--workspace-accent)]" />
                                <strong>制作模型</strong>
                                <span>{catalogQuery.isLoading ? "正在读取可用模型…" : "已自动选好，可按需更换"}</span>
                            </div>
                            {(Object.keys(CAPABILITY_LABEL) as DramaCapability[]).map((capability) => (
                                <div key={capability} className="drama-compose-model-row">
                                    <span>{CAPABILITY_LABEL[capability]}</span>
                                    <DramaModelPicker
                                        capability={capability}
                                        size="sm"
                                        showPrice={false}
                                        aspectRatio={aspectRatio}
                                        value={resolvedModels?.[capability]}
                                        placeholder={`选择${CAPABILITY_LABEL[capability]}模型`}
                                        onChange={(choice) => {
                                            setModels((current) => ({ ...current, [capability]: choice }));
                                            if (capability !== "video" || !catalogQuery.data) return;
                                            const next = catalogQuery.data.options.video?.find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(choice));
                                            if (!next) return;
                                            // 模型与分辨率一起更新：新模型支持就保留，不支持就回到它的默认档。
                                            setVideoResolution((current) => dramaResolutionAfterModelChange(next, current));
                                        }}
                                    />
                                </div>
                            ))}
                            <div className="drama-compose-model-row">
                                <span>视频分辨率</span>
                                <VideoResolutionField option={videoOption} value={videoResolution} onChange={setVideoResolution} />
                            </div>
                            {videoRatioProblem ? (
                                <p className="drama-cfg-note" role="alert">
                                    当前视频模型{videoRatioProblem}，请换模型或改画幅。
                                </p>
                            ) : null}
                            {videoResolutionProblem ? (
                                <p className="drama-cfg-note">
                                    当前视频模型{videoResolutionProblem}，实际按模型默认{videoOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(videoOption.defaultVideoResolution)}` : ""}出片。
                                </p>
                            ) : null}
                            {videoOption?.generateAudio === false ? <p className="drama-cfg-note">当前视频模型不同步生成声音，剧情段视频没有对白与音效。</p> : null}
                        </section>
                        <section className="drama-compose-models" aria-label="稳定性与成片增强">
                            <div className="drama-compose-models-head">
                                <ShieldCheck className="size-4 text-[var(--workspace-accent)]" />
                                <strong>稳定护航与质感</strong>
                                <span>自动消化模型波动</span>
                            </div>
                            <div className="drama-compose-switch-row">
                                <span>
                                    <strong>模型异常自动切备用</strong>
                                    <small>限流或波动时无感切同能力健康模型</small>
                                </span>
                                <Switch size="small" aria-label="模型异常自动切备用" checked={autoFallbackModel} onChange={setAutoFallbackModel} />
                            </div>
                            <div className="drama-compose-switch-row">
                                <span>
                                    <strong>安全拦截自动润色</strong>
                                    <small>触发安全规范时自动改写克制表达重试</small>
                                </span>
                                <Switch size="small" aria-label="安全拦截自动润色" checked={autoSafeRewrite} onChange={setAutoSafeRewrite} />
                            </div>
                            <div className="drama-compose-switch-row">
                                <span>
                                    <strong>主角定妆防降级锁</strong>
                                    <small>主角参考图未就绪时不退回纯文字硬拍</small>
                                </span>
                                <Switch size="small" aria-label="主角定妆防降级锁" checked={strictCastReferences} onChange={setStrictCastReferences} />
                            </div>
                            <div className="drama-compose-switch-row">
                                <span>
                                    <strong>关键帧先行（首帧图 → 视频）</strong>
                                    <small>新场景首段先出高清起幅图，构图更稳</small>
                                </span>
                                <Switch size="small" aria-label="关键帧先行" checked={keyframeFirst} onChange={setKeyframeFirst} />
                            </div>
                        </section>
                        <div className="drama-field">
                            <div className="drama-field-label">
                                <span>预算上限</span>
                                <small>留空或 0 为不限，达到后自动暂停</small>
                            </div>
                            <InputNumber className="!w-full" min={0} precision={0} value={budgetCredits} onChange={(value) => setBudgetCredits(value ?? 0)} suffix="积分" aria-label="预算上限" />
                        </div>
                        {unavailableCapabilities.length ? (
                            <p className="flex items-start gap-2 text-[var(--fs-tiny)] leading-5 text-[var(--status-error)]">
                                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                                还没有可用的{unavailableCapabilities.map((capability) => CAPABILITY_LABEL[capability]).join("、")}模型，请联系管理员在后台开通。
                            </p>
                        ) : null}
                        {noFittingVideo ? (
                            <p className="flex items-start gap-2 text-[var(--fs-tiny)] leading-5 text-[var(--status-error)]">
                                <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                                {videoContinuity !== "parallel" ? `没有能按 ${aspectRatio} 尾帧续接出片的视频模型，请换画幅、改用并行出片或联系管理员。` : `没有能按 ${aspectRatio} 出片的视频模型，请换画幅或联系管理员。`}
                            </p>
                        ) : null}
                    </div>
                    <footer className="drama-compose-launch">
                        <div className="drama-compose-estimate">
                            <div>
                                <b>{estimate ? `${estimate.episodes} 集` : "—"}</b>
                                <span>约 {estimate?.durationMinutes ?? "—"} 分钟</span>
                            </div>
                            <div>
                                <b>{estimate ? formatCount(estimate.shots) : "—"}</b>
                                <span>镜头</span>
                            </div>
                            <div title={estimate?.priced ? `预计积分 ${formatCredits(estimate.minMicrocredits)}–${formatCredits(estimate.maxMicrocredits)}` : undefined}>
                                <b className="is-wrap">{estimate?.priced ? `${formatCredits(estimate.minMicrocredits)}–${formatCredits(estimate.maxMicrocredits)}` : "—"}</b>
                                <span>预计积分</span>
                            </div>
                        </div>
                        {mediaMode === "manual" ? (
                            <div className="text-[var(--fs-tiny)] text-foreground/50">开工只消耗文本模型费用；剧本、设定与段提示词确认后，再逐集生成参考图与视频</div>
                        ) : reviewMode === "sample" && estimate?.priced ? (
                            <div className="text-[var(--fs-tiny)] text-foreground/50">先做第 1 集样片，约 {formatCredits(estimate.sampleMicrocredits)} 积分，确认后再跑全剧</div>
                        ) : null}
                        {estimate?.note ? <div className="text-[var(--fs-micro)] text-foreground/40">{estimate.note}</div> : null}
                        {!selectedIndexes.length ? <div className="text-[var(--fs-tiny)] text-[var(--status-error)]">请至少选择 1 章</div> : null}
                        <Button type="primary" size="large" block icon={<Play className="size-4" />} disabled={!canStart} loading={create.isPending && create.variables === true} onClick={() => create.mutate(true)}>
                            {productionRoute?.start ?? (mediaMode === "manual" ? "开始改编剧本与分镜" : "按自定义路线开工")}
                            {reservedCount && selectedIndexes.length ? `（${formatCount(selectedIndexes.length)} 章）` : ""}
                        </Button>
                        <Button size="large" block disabled={!canSaveDraft} loading={create.isPending && create.variables === false} onClick={() => create.mutate(false)}>
                            保存为草稿
                        </Button>
                    </footer>
                </aside>
            </div>
        </WorkspacePage>
    );
}
