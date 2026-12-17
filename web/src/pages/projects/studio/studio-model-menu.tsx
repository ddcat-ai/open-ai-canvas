import { useId, useMemo, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Popover } from "antd";
import { ChevronDown } from "lucide-react";

import { ModelIcon } from "@/components/model-picker";
import { dramaKeys } from "@/lib/canvas/canvas-short-drama-contract";
import { dramaChoiceKey, dramaChoiceToModel, dramaResolutionAfterModelChange, dramaVideoRatioIssue } from "@/lib/drama/model-choice";
import { updateDramaSettings, type DramaCapability, type DramaModelCatalog, type DramaModelChoice, type DramaModels, type DramaSettings, type DramaSummary } from "@/services/api/drama";
import { ApiError } from "@/services/api/request";
import { modelDisplayName, modelIcon, useEffectiveConfig } from "@/stores/use-config-store";

import { DramaModelPicker, useDramaModelCatalog } from "../drama-model-picker";
import "./studio-model-menu.css";

const defaultRows = [
    { key: "text", label: "文本模型" },
    { key: "image", label: "图片模型" },
    { key: "video", label: "视频模型" },
] as const;

const referenceRows = [
    { key: "characterImage", resolution: "resolution", label: "角色" },
    { key: "sceneImage", resolution: "sceneResolution", label: "场景" },
    { key: "propImage", resolution: "propResolution", label: "道具" },
] as const;

type MenuModelKey = (typeof defaultRows)[number]["key"] | (typeof referenceRows)[number]["key"];
type ModelDraft = { revision: number; source: DramaSettings; models: DramaModels };

function applySelectedModels({ source, models }: ModelDraft, catalog?: DramaModelCatalog) {
    const settings = { ...source, models };
    const resetResolutions: string[] = [];
    const optionFor = (capability: DramaCapability, choice?: DramaModelChoice) => catalog?.options[capability].find((option) => dramaChoiceKey(option.choice) === dramaChoiceKey(choice));
    const video = optionFor("video", models.video);
    const videoChanged = dramaChoiceKey(source.models.video) !== dramaChoiceKey(models.video);
    let issue = "";
    if (videoChanged && video) {
        settings.videoResolution = dramaResolutionAfterModelChange(video, source.videoResolution);
        if (source.videoResolution && !settings.videoResolution) resetResolutions.push("视频");
        issue = dramaVideoRatioIssue(video, settings.aspectRatio);
        if (!issue && settings.videoContinuity !== "parallel" && !video.tailFrameChain) issue = "该视频模型不支持当前的尾帧续接方式。";
    }
    for (const row of referenceRows) {
        const prior = dramaChoiceKey(source.models[row.key]) || dramaChoiceKey(source.models.image);
        const selected = dramaChoiceKey(models[row.key]) ? models[row.key] : models.image;
        if (prior === dramaChoiceKey(selected)) continue;
        const option = optionFor("image", selected);
        if (!option) continue;
        const ratio = row.key === "characterImage" ? source.assets.characterRatio : "16:9";
        if (!issue && ratio && option.imageRatios?.length && !option.imageRatios.includes(ratio)) issue = `${row.label}图片模型不支持当前的 ${ratio} 画幅。`;
        const tier = source.assets[row.resolution];
        if (tier && !option.imageResolutions?.includes(tier)) {
            settings.assets = { ...settings.assets, [row.resolution]: undefined };
            resetResolutions.push(`${row.label}图`);
        }
    }
    return { settings, issue, resetResolutions };
}

export function StudioModelMenu({ projectId, summary, onChanged }: { projectId: string; summary: DramaSummary; onChanged: () => void }) {
    const queryClient = useQueryClient();
    const config = useEffectiveConfig();
    const [draft, setDraft] = useState<ModelDraft | null>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const panelId = useId();
    const { settings, revision } = summary.production;
    const currentText = settings.models.text;
    const currentKey = dramaChoiceKey(currentText);
    const configured = useMemo(() => dramaChoiceToModel(config, "text", currentText), [config, currentText]);
    const configuredIcon = configured && modelIcon(config, configured);
    const catalog = useDramaModelCatalog(Boolean(draft || (currentKey && (!currentText?.label || !configuredIcon))));
    const currentOption = catalog.data?.options.text.find((option) => dramaChoiceKey(option.choice) === currentKey);
    const triggerName = currentText?.label || currentOption?.label || currentText?.modelKey || (configured && modelDisplayName(config, configured)) || currentText?.logicalModelId || "选择模型";
    const modelUpdate = draft && applySelectedModels(draft, catalog.data);
    const dirty = draft && [...defaultRows, ...referenceRows].some(({ key }) => dramaChoiceKey(draft.models[key]) !== dramaChoiceKey(draft.source.models[key]));
    const stale = draft && draft.revision !== revision;
    const close = () => {
        setDraft(null);
        triggerRef.current?.focus({ preventScroll: true });
    };
    const save = useMutation({
        mutationFn: (input: { settings: DramaSettings; expectedRevision: number }) => updateDramaSettings(projectId, input),
        onSuccess: (result) => {
            queryClient.setQueryData(dramaKeys.summary(projectId), result);
            close();
            onChanged();
        },
        onError: (error) => {
            if (error instanceof ApiError && error.reason === "drama_settings_revision_conflict") void queryClient.invalidateQueries({ queryKey: dramaKeys.summary(projectId), exact: true });
        },
    });
    const change = (key: MenuModelKey, choice: DramaModelChoice) => {
        setDraft((previous) => (previous ? { ...previous, models: { ...previous.models, [key]: choice } } : null));
        save.reset();
    };
    return (
        <Popover
            trigger="click"
            placement="bottomRight"
            align={{ overflow: { adjustY: true, shiftX: true } }}
            open={Boolean(draft)}
            arrow={false}
            destroyOnHidden
            onOpenChange={(open) => {
                if (save.isPending) return;
                save.reset();
                setDraft(open ? { revision, source: settings, models: settings.models } : null);
            }}
            classNames={{ root: "studio-model-popover", container: "studio-model-surface" }}
            content={
                <section
                    id={panelId}
                    role="dialog"
                    aria-label="制作模型"
                    className="studio-model-panel"
                    tabIndex={-1}
                    ref={focusModelPanel}
                    onKeyDown={(event) => {
                        if (event.key === "Escape" && !event.defaultPrevented && !save.isPending) {
                            event.stopPropagation();
                            close();
                        }
                    }}
                >
                    {draft && modelUpdate && (
                        <>
                            <header>
                                <h2>制作模型</h2>
                                <span>用于之后提交的制作任务</span>
                            </header>
                            <div className="studio-model-scroll">
                                {catalog.isError ? (
                                    <p role="alert" className="studio-model-message">
                                        {catalog.error.message}
                                        <button type="button" onClick={() => void catalog.refetch()}>
                                            重新加载
                                        </button>
                                    </p>
                                ) : catalog.isPending ? (
                                    <p role="status">正在读取制作模型…</p>
                                ) : (
                                    <fieldset className="studio-model-fields" disabled={save.isPending}>
                                        <fieldset>
                                            <legend>默认模型</legend>
                                            {defaultRows.map(({ key, label }) => (
                                                <div className="studio-model-row" role="group" aria-label={label} key={key}>
                                                    <span className="studio-model-row-label">{label}</span>
                                                    <DramaModelPicker
                                                        capability={key}
                                                        value={draft.models[key]}
                                                        placeholder={label}
                                                        size="sm"
                                                        adaptiveTrigger
                                                        showPrice={false}
                                                        aspectRatio={settings.aspectRatio}
                                                        onChange={(choice) => change(key, choice)}
                                                        popoverClassName="studio-model-options"
                                                    />
                                                </div>
                                            ))}
                                        </fieldset>
                                        <fieldset>
                                            <legend>参考图模型</legend>
                                            {referenceRows.map(({ key, label }) => {
                                                const inherited = !dramaChoiceKey(draft.models[key]);
                                                return (
                                                    <div className="studio-model-row" role="group" aria-label={`${label}图片模型`} key={key}>
                                                        <span className="studio-model-row-label">
                                                            {label}
                                                            <button type="button" className="studio-model-inherit" aria-label={`${label}图片模型跟随默认`} aria-pressed={inherited} disabled={inherited} onClick={() => change(key, {})}>
                                                                {inherited ? "已跟随默认" : "跟随默认"}
                                                            </button>
                                                        </span>
                                                        <DramaModelPicker
                                                            capability="image"
                                                            value={inherited ? draft.models.image : draft.models[key]}
                                                            placeholder={`${label}图片模型`}
                                                            size="sm"
                                                            adaptiveTrigger
                                                            showPrice={false}
                                                            onChange={(choice) => change(key, choice)}
                                                            popoverClassName="studio-model-options"
                                                        />
                                                    </div>
                                                );
                                            })}
                                        </fieldset>
                                    </fieldset>
                                )}
                                {modelUpdate.resetResolutions.length > 0 && (
                                    <p role="status" className="studio-model-message">
                                        {modelUpdate.resetResolutions.join("、")}的原分辨率不受支持，保存时将改用新模型的默认分辨率。
                                    </p>
                                )}
                                {modelUpdate.issue && (
                                    <p role="alert" className="studio-model-message">
                                        {modelUpdate.issue}
                                    </p>
                                )}
                                {save.isError && (
                                    <p role="alert" className="studio-model-message">
                                        {save.error.message}
                                    </p>
                                )}
                                {stale && (
                                    <p role="alert" className="studio-model-message">
                                        项目设置已更新，请取消后重新打开并选择模型。
                                    </p>
                                )}
                            </div>
                            <footer>
                                <button type="button" onClick={close} disabled={save.isPending}>
                                    取消
                                </button>
                                <button
                                    type="button"
                                    className="studio-model-save"
                                    disabled={!dirty || Boolean(stale) || Boolean(modelUpdate.issue) || !catalog.isSuccess || save.isPending}
                                    onClick={() => save.mutate({ settings: modelUpdate.settings, expectedRevision: draft.revision })}
                                >
                                    {save.isPending ? "保存中…" : "保存"}
                                </button>
                            </footer>
                        </>
                    )}
                </section>
            }
        >
            <button
                type="button"
                ref={triggerRef}
                className="studio-model-trigger"
                aria-label={`制作模型：${triggerName}`}
                title={`制作模型：${triggerName}`}
                aria-haspopup="dialog"
                aria-expanded={Boolean(draft)}
                aria-controls={draft ? panelId : undefined}
            >
                <ModelIcon icon={configuredIcon || currentOption?.icon} />
                <span className="studio-model-trigger-name">{triggerName}</span>
                <ChevronDown className="studio-model-trigger-chevron" aria-hidden="true" />
            </button>
        </Popover>
    );
}

function focusModelPanel(panel: HTMLElement | null) {
    panel?.focus({ preventScroll: true });
}
