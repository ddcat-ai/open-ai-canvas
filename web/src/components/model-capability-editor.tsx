import { ImageSizePresetsEditor } from "./image-size-presets-editor";
import { imageSizeConfigWithPresets, imageSizePresets } from "@/lib/image-size-presets";
import { Input, InputNumber } from "antd";
import { Switch } from "@/components/ui/base/switch";
import { Checkbox } from "@/components/ui/base/checkbox";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import type { ReactNode } from "react";
import {
    THINKING_LEVELS,
    THINKING_LEVEL_LABELS,
    THINKING_PRESETS,
    thinkingLevelsFor,
    thinkingPresetConfig,
    withThinkingLevels,
    type TextThinkingConfig,
    type ThinkingLevel,
    type ThinkingMode,
    type ThinkingSwitchKind,
    type ThinkingIntensityKind,
} from "@/lib/text-thinking";

import {
    DEFAULT_VIDEO_PROCESSING_MAX_SOURCE_SECONDS,
    MEDIAKIT_DEPTH_MAX_SOURCE_SECONDS,
    defaultImageCapabilityConfig,
    defaultModelCapabilityConfig,
    normalizeModelCapabilityConfig,
    type ImageCapabilityConfig,
    type ImageResponseFormat,
    type ModelCapabilityConfig,
    type TextCapabilityConfig,
    type VideoCapabilityConfig,
} from "@/lib/model-capabilities";
import type { ModelProtocol, ModelProtocolWorkflow } from "@/lib/model-protocols";
import { ImageParameterSchemaEditor, ImageParameterSizeEditor } from "@/components/image-parameter-fields";
import { updateImageParameterSchema, resolveImageParameters, type ImageParameter } from "@/lib/image-parameters";
import { cleanVideoScreenSpecValues, findProtocolWorkflow, resolveWorkflowVideoScreenSpec, updateWorkflowVideoScreenSpec } from "@/lib/video-screen-specs";
import { VIDEO_RESOLUTION_CAPABILITY_OPTIONS } from "@/lib/video-generation-options";
import { Select } from "@/components/ui/base/select";

const ratioOptions = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const operationOptions = [
    { label: "文生视频", value: "text_to_video" },
    { label: "图生视频", value: "image_to_video" },
    { label: "全模态参考", value: "reference_to_video" },
    { label: "视频续写", value: "extend" },
    { label: "局部修改", value: "inpaint" },
    { label: "元素替换", value: "replace_element" },
    { label: "运镜调整", value: "camera_motion" },
    { label: "风格迁移", value: "style_transfer" },
    { label: "音频生视频", value: "audio_to_video" },
    { label: "画质增强", value: "enhance" },
    { label: "相对深度", value: "depth" },
];

function ImageSizeHelp() {
    return <p className="text-[var(--fs-label)] leading-relaxed text-foreground/60">按分辨率配置支持的比例，尺寸自动换算。size 发送像素，aspect_ratio 发送比例；独立分辨率由模型协议适配。实际输出尺寸以上游为准。</p>;
}

type Props = {
    value?: ModelCapabilityConfig;
    onChange?: (value: ModelCapabilityConfig) => void;
    protocol?: ModelProtocol;
    capability?: "text" | "image" | "video";
    model?: string;
    workflows?: ModelProtocolWorkflow[];
    imageParameters?: ImageParameter[];
    disabled?: boolean;
    templateEditing?: boolean;
    section?: "all" | "protocol" | "references";
};

export function ModelCapabilityEditor({ value, onChange, protocol, capability = "video", model = "", workflows = [], imageParameters, disabled = false, templateEditing = false, section = "all" }: Props) {
    if (capability === "text") {
        return <TextCapabilityEditor value={value} onChange={onChange} protocol={protocol} disabled={disabled} section={section} />;
    }
    if (capability === "image") {
        return <ImageCapabilityEditor value={value} onChange={onChange} protocol={protocol} model={model} imageParameters={imageParameters} disabled={disabled} templateEditing={templateEditing} section={section} />;
    }
    const workflow = findProtocolWorkflow(workflows, protocol, model);
    const storedProfile = normalizeModelCapabilityConfig(value || defaultModelCapabilityConfig(protocol, model)).video!;
    const autoDL = protocol === "autodl-comfyui";
    const profile = autoDL ? resolveWorkflowVideoScreenSpec(storedProfile, workflow) : storedProfile;
    const update = (patch: Partial<VideoCapabilityConfig>) => onChange?.({ version: 1, video: { ...profile, ...patch } });
    const updateReferences = (patch: Partial<VideoCapabilityConfig["references"]>) => update({ references: { ...profile.references, ...patch } });
    const updateDuration = (patch: Partial<VideoCapabilityConfig["duration"]>) => update({ duration: { ...profile.duration, ...patch } });
    const durationValues = (profile.duration.values || []).join(",");
    const resolutionOptions = Array.from(new Set([...VIDEO_RESOLUTION_CAPABILITY_OPTIONS, ...profile.resolutions]));
    const autoDLSpecFields = <AutoDLScreenSpecFields profile={profile} workflow={workflow} disabled={disabled} onChange={(video) => onChange?.({ version: 1, video })} />;
    // 视频处理模型（画质增强等）：帧率策略与源视频时长上限；生成模型不显示。
    const processing = profile.processing;
    const depthProcessing = profile.defaultOperation === "depth";
    const maxProcessingSeconds = depthProcessing ? MEDIAKIT_DEPTH_MAX_SOURCE_SECONDS : DEFAULT_VIDEO_PROCESSING_MAX_SOURCE_SECONDS;
    const processingFields = processing ? (
        <div className="grid gap-3 sm:grid-cols-2">
            {depthProcessing ? (
                <p className="text-sm text-muted-foreground">固定 standard 档，不提供输出分辨率、帧率或码率选项。</p>
            ) : (
                <Field label="帧率策略">
                    <Select
                        className="w-full"
                        disabled={disabled}
                        value={processing.fpsPolicy}
                        options={[
                            { label: "保持原帧率（按 ≤30fps 档预扣）", value: "keep_source" },
                            { label: "用户选择帧率", value: "user_select" },
                        ]}
                        onChange={(fpsPolicy) =>
                            update({ processing: fpsPolicy === "user_select" ? { ...processing, fpsPolicy, fpsOptions: processing.fpsOptions?.length ? processing.fpsOptions : [30, 60] } : { fpsPolicy, maxSourceSeconds: processing.maxSourceSeconds } })
                        }
                    />
                </Field>
            )}
            {processing.fpsPolicy === "user_select" ? (
                <Field label="可选帧率（15–120，逗号分隔）">
                    <Input disabled={disabled} value={(processing.fpsOptions || []).join(",")} placeholder="例如：30,60" onChange={(event) => update({ processing: { ...processing, fpsOptions: parseIntegerList(event.target.value) } })} />
                </Field>
            ) : null}
            <NumberField
                label={`源视频最长秒数（≤${maxProcessingSeconds}）`}
                value={processing.maxSourceSeconds || maxProcessingSeconds}
                min={1}
                max={maxProcessingSeconds}
                disabled={disabled}
                onChange={(value) => update({ processing: { ...processing, maxSourceSeconds: value || maxProcessingSeconds } })}
            />
        </div>
    ) : null;

    if (section === "references") {
        return (
            <div className="admin-capability-reference-editor">
                <div className="admin-capability-reference-grid">
                    <ReferenceCard title="图片引用" description="首帧、参考图与多图输入限制">
                        <NumberField label="最少图片引用" value={profile.references.minImages} min={0} max={profile.references.maxImages} disabled={disabled} onChange={(value) => updateReferences({ minImages: value || 0 })} />
                        <NumberField
                            label="最大图片引用"
                            value={profile.references.maxImages}
                            min={0}
                            disabled={disabled}
                            onChange={(value) => {
                                const maxImages = value || 0;
                                updateReferences({ maxImages, minImages: Math.min(profile.references.minImages, maxImages) });
                            }}
                        />
                        <NumberField label="单张图片上限 MB" value={bytesToMB(profile.references.maxImageBytes)} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxImageBytes: mbToBytes(value) })} />
                    </ReferenceCard>
                    <ReferenceCard title="音频引用" description="音频输入与同步输出限制">
                        <NumberField label="最大音频引用" value={profile.references.maxAudios} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxAudios: value || 0 })} />
                        <NumberField label="单个音频上限 MB" value={bytesToMB(profile.references.maxAudioBytes)} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxAudioBytes: mbToBytes(value) })} />
                        <NumberField label="单个音频最长秒数" value={profile.references.maxAudioDurationSeconds} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxAudioDurationSeconds: value || 0 })} />
                        <BooleanField label="同步音频" value={profile.generateAudio} disabled={disabled} onChange={(generateAudio) => update({ generateAudio })} />
                    </ReferenceCard>
                    <ReferenceCard title="视频引用" description="视频数量、大小与时长限制">
                        <NumberField label="最大视频引用" value={profile.references.maxVideos} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxVideos: value || 0 })} />
                        <NumberField label="单个视频上限 MB" value={bytesToMB(profile.references.maxVideoBytes)} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxVideoBytes: mbToBytes(value) })} />
                        <NumberField label="单个视频最长秒数" value={profile.references.maxVideoDurationSeconds} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxVideoDurationSeconds: value || 0 })} />
                    </ReferenceCard>
                    <ReferenceCard title="通用限制" description="所有视频请求共用的基础约束">
                        <NumberField label="提示词最大字符数" value={profile.references.promptMaxChars} min={1} disabled={disabled} onChange={(value) => updateReferences({ promptMaxChars: value || 1 })} />
                        <BooleanField label="水印" value={profile.watermark} disabled={disabled} onChange={(watermark) => update({ watermark })} />
                    </ReferenceCard>
                </div>
            </div>
        );
    }

    if (section === "protocol") {
        return (
            <div className="admin-capability-protocol-editor">
                <div className="admin-capability-protocol-grid">
                    <ProtocolParameterCard step="01" title="生成方式" description="允许的任务类型与默认任务">
                        <Field label="支持模式">
                            <Select
                                mode="multiple"
                                className="w-full"
                                disabled={disabled}
                                value={profile.operations}
                                options={operationOptions}
                                onChange={(operations) => update({ operations, defaultOperation: operations.includes(profile.defaultOperation) ? profile.defaultOperation : operations[0] || "text_to_video" })}
                            />
                        </Field>
                        <Field label="默认模式">
                            <Select
                                className="w-full"
                                disabled={disabled}
                                value={profile.defaultOperation}
                                options={operationOptions.filter((item) => profile.operations.includes(item.value))}
                                onChange={(defaultOperation) => update({ defaultOperation })}
                            />
                        </Field>
                    </ProtocolParameterCard>
                    <ProtocolParameterCard step="02" title="输出时长" description="定义可用秒数及默认时长">
                        <SegmentedControl
                            block
                            disabled={disabled}
                            value={profile.duration.selection}
                            options={[
                                { label: "范围", value: "range" },
                                { label: "固定值", value: "enum" },
                            ]}
                            onChange={(value) =>
                                updateDuration(
                                    value === "enum"
                                        ? { selection: "enum", values: profile.duration.values?.length ? profile.duration.values : [profile.duration.default] }
                                        : { selection: "range", min: profile.duration.min || 1, max: profile.duration.max || 15, step: profile.duration.step || 1 },
                                )
                            }
                        />
                        {profile.duration.selection === "enum" ? (
                            <Field label="固定时长（秒）">
                                <Input
                                    disabled={disabled}
                                    value={durationValues}
                                    placeholder="例如：5,10"
                                    onChange={(event) => updateDuration({ values: parseIntegerList(event.target.value), default: parseIntegerList(event.target.value)[0] || profile.duration.default })}
                                />
                            </Field>
                        ) : (
                            <div className="admin-capability-duration-grid">
                                <NumberField label="最短" value={profile.duration.min} min={1} disabled={disabled} onChange={(value) => updateDuration({ min: value || 1 })} />
                                <NumberField label="最长" value={profile.duration.max} min={1} disabled={disabled} onChange={(value) => updateDuration({ max: value || 1 })} />
                                <NumberField label="步长" value={profile.duration.step} min={1} disabled={disabled} onChange={(value) => updateDuration({ step: value || 1 })} />
                                <NumberField label="默认" value={profile.duration.default} min={1} disabled={disabled} onChange={(value) => updateDuration({ default: value || 1 })} />
                            </div>
                        )}
                    </ProtocolParameterCard>
                    <ProtocolParameterCard step="03" title="画面规格" description="控制比例、分辨率及默认输出">
                        {autoDL ? (
                            autoDLSpecFields
                        ) : (
                            <div className="admin-capability-spec-grid">
                                <Field label="支持比例">
                                    <Select
                                        mode="multiple"
                                        className="w-full"
                                        disabled={disabled}
                                        value={profile.ratios}
                                        options={ratioOptions.map((item) => ({ label: item, value: item }))}
                                        onChange={(ratios) => update({ ratios, defaultRatio: ratios.includes(profile.defaultRatio) ? profile.defaultRatio : ratios[0] || "16:9" })}
                                    />
                                </Field>
                                <Field label="默认比例">
                                    <Select className="w-full" disabled={disabled} value={profile.defaultRatio} options={profile.ratios.map((item) => ({ label: item, value: item }))} onChange={(defaultRatio) => update({ defaultRatio })} />
                                </Field>
                                <Field label="输出分辨率">
                                    <Select
                                        mode="tags"
                                        className="admin-capability-tags w-full"
                                        disabled={disabled}
                                        value={profile.resolutions}
                                        tokenSeparators={[","]}
                                        placeholder="选择或输入模型档位"
                                        options={resolutionOptions.map((item) => ({ label: item.toUpperCase(), value: item }))}
                                        onChange={(resolutions) => update({ resolutions, defaultResolution: resolutions.includes(profile.defaultResolution) ? profile.defaultResolution : resolutions[0] || "" })}
                                    />
                                </Field>
                                <Field label="默认分辨率">
                                    <Select
                                        className="w-full"
                                        disabled={disabled}
                                        value={profile.defaultResolution}
                                        options={profile.resolutions.map((item) => ({ label: item.toUpperCase(), value: item }))}
                                        onChange={(defaultResolution) => update({ defaultResolution })}
                                    />
                                </Field>
                            </div>
                        )}
                    </ProtocolParameterCard>
                    {processingFields ? (
                        <ProtocolParameterCard step="04" title="视频处理" description="帧率策略与源视频时长上限；任务轮询上限 1 小时">
                            {processingFields}
                        </ProtocolParameterCard>
                    ) : null}
                </div>
            </div>
        );
    }

    return (
        <div className="admin-capability-editor space-y-3 rounded-md bg-muted/10 p-3">
            <div className="admin-capability-editor-heading flex flex-wrap items-start justify-between gap-2">
                <div>
                    <div className="text-sm font-medium">视频能力参数</div>
                    <div className="mt-0.5 text-[var(--fs-tiny)] text-foreground/48">这些参数会同步到创造页、画布和生成校验</div>
                </div>
                <span className="text-[var(--fs-tiny)] text-foreground/40">协议模板可继续调整</span>
            </div>

            <CapabilityGroup title="视频" description="生成方式、输出规格与视频引用约束">
                <CapabilityBlock title="生成方式">
                    <div className="grid gap-3 sm:grid-cols-2">
                        <Field label="支持模式">
                            <Select
                                mode="multiple"
                                className="w-full"
                                disabled={disabled}
                                value={profile.operations}
                                options={operationOptions}
                                onChange={(operations) => update({ operations, defaultOperation: operations.includes(profile.defaultOperation) ? profile.defaultOperation : operations[0] || "text_to_video" })}
                            />
                        </Field>
                        <Field label="默认模式">
                            <Select
                                className="w-full"
                                disabled={disabled}
                                value={profile.defaultOperation}
                                options={operationOptions.filter((item) => profile.operations.includes(item.value))}
                                onChange={(defaultOperation) => update({ defaultOperation })}
                            />
                        </Field>
                    </div>
                </CapabilityBlock>
                <CapabilityBlock title="输出时长">
                    <SegmentedControl
                        block
                        disabled={disabled}
                        value={profile.duration.selection}
                        options={[
                            { label: "范围", value: "range" },
                            { label: "固定值", value: "enum" },
                        ]}
                        onChange={(value) =>
                            updateDuration(
                                value === "enum"
                                    ? { selection: "enum", values: profile.duration.values?.length ? profile.duration.values : [profile.duration.default] }
                                    : { selection: "range", min: profile.duration.min || 1, max: profile.duration.max || 15, step: profile.duration.step || 1 },
                            )
                        }
                    />
                    {profile.duration.selection === "enum" ? (
                        <Field label="固定时长（秒）">
                            <Input
                                disabled={disabled}
                                value={durationValues}
                                placeholder="例如：5,10"
                                onChange={(event) => updateDuration({ values: parseIntegerList(event.target.value), default: parseIntegerList(event.target.value)[0] || profile.duration.default })}
                            />
                        </Field>
                    ) : (
                        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
                            <NumberField label="最短" value={profile.duration.min} min={1} disabled={disabled} onChange={(value) => updateDuration({ min: value || 1 })} />
                            <NumberField label="最长" value={profile.duration.max} min={1} disabled={disabled} onChange={(value) => updateDuration({ max: value || 1 })} />
                            <NumberField label="步长" value={profile.duration.step} min={1} disabled={disabled} onChange={(value) => updateDuration({ step: value || 1 })} />
                            <NumberField label="默认" value={profile.duration.default} min={1} disabled={disabled} onChange={(value) => updateDuration({ default: value || 1 })} />
                        </div>
                    )}
                </CapabilityBlock>
                <CapabilityBlock title="画面规格">
                    {autoDL ? (
                        autoDLSpecFields
                    ) : (
                        <div className="grid gap-3 sm:grid-cols-2">
                            <Field label="画面比例">
                                <Select
                                    mode="multiple"
                                    className="w-full"
                                    disabled={disabled}
                                    value={profile.ratios}
                                    options={ratioOptions.map((item) => ({ label: item, value: item }))}
                                    onChange={(ratios) => update({ ratios, defaultRatio: ratios.includes(profile.defaultRatio) ? profile.defaultRatio : ratios[0] || "16:9" })}
                                />
                            </Field>
                            <Field label="默认比例">
                                <Select className="w-full" disabled={disabled} value={profile.defaultRatio} options={profile.ratios.map((item) => ({ label: item, value: item }))} onChange={(defaultRatio) => update({ defaultRatio })} />
                            </Field>
                            <Field label="输出分辨率">
                                <Select
                                    mode="tags"
                                    className="admin-capability-tags w-full"
                                    disabled={disabled}
                                    value={profile.resolutions}
                                    tokenSeparators={[","]}
                                    placeholder="选择标准档位或输入 768p 等模型专属值"
                                    options={resolutionOptions.map((item) => ({ label: item.toUpperCase(), value: item }))}
                                    onChange={(resolutions) => update({ resolutions, defaultResolution: resolutions.includes(profile.defaultResolution) ? profile.defaultResolution : resolutions[0] || "" })}
                                />
                            </Field>
                            <Field label="默认分辨率">
                                <Select
                                    className="w-full"
                                    disabled={disabled}
                                    value={profile.defaultResolution}
                                    options={profile.resolutions.map((item) => ({ label: item.toUpperCase(), value: item }))}
                                    onChange={(defaultResolution) => update({ defaultResolution })}
                                />
                            </Field>
                        </div>
                    )}
                </CapabilityBlock>
                {processingFields ? <CapabilityBlock title="视频处理">{processingFields}</CapabilityBlock> : null}
                {section === "all" ? (
                    <CapabilityBlock title="视频引用">
                        <Field label="参考音视频时长预算">
                            <Select
                                className="w-full"
                                disabled={disabled}
                                value={profile.references.durationBudgetMode || "combined"}
                                options={[
                                    { value: "combined", label: "合计计时：音色占用参考视频时长预算" },
                                    { value: "independent", label: "分别计时：视频和音频各用自己的上限（Wan 3.0）" },
                                ]}
                                onChange={(durationBudgetMode) => updateReferences({ durationBudgetMode })}
                            />
                            <p className="text-xs text-[var(--text-secondary)]">合计计时会为音色缩短原片分段；分别计时按音频上限裁切音色，不扣视频秒数。输入视频与输出时长的组合限制仍由模型协议校验。</p>
                        </Field>
                        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                            <NumberField label="最大视频引用" value={profile.references.maxVideos} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxVideos: value || 0 })} />
                            <NumberField label="单个视频上限 MB" value={bytesToMB(profile.references.maxVideoBytes)} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxVideoBytes: mbToBytes(value) })} />
                            <NumberField label="单个视频最长秒数" value={profile.references.maxVideoDurationSeconds} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxVideoDurationSeconds: value || 0 })} />
                        </div>
                    </CapabilityBlock>
                ) : null}
            </CapabilityGroup>

            {section === "all" ? (
                <>
                    <CapabilityGroup title="图片" description="首帧、参考图与多图输入约束">
                        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                            <NumberField label="最少图片引用" value={profile.references.minImages} min={0} max={profile.references.maxImages} disabled={disabled} onChange={(value) => updateReferences({ minImages: value || 0 })} />
                            <NumberField
                                label="最大图片引用"
                                value={profile.references.maxImages}
                                min={0}
                                disabled={disabled}
                                onChange={(value) => {
                                    const maxImages = value || 0;
                                    updateReferences({ maxImages, minImages: Math.min(profile.references.minImages, maxImages) });
                                }}
                            />
                            <NumberField label="单张图片上限 MB" value={bytesToMB(profile.references.maxImageBytes)} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxImageBytes: mbToBytes(value) })} />
                        </div>
                    </CapabilityGroup>

                    <CapabilityGroup title="音频" description="音频引用与视频同步音频输出">
                        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                            <NumberField label="最大音频引用" value={profile.references.maxAudios} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxAudios: value || 0 })} />
                            <NumberField label="单个音频上限 MB" value={bytesToMB(profile.references.maxAudioBytes)} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxAudioBytes: mbToBytes(value) })} />
                            <NumberField label="单个音频最长秒数" value={profile.references.maxAudioDurationSeconds} min={0} disabled={disabled} onChange={(value) => updateReferences({ maxAudioDurationSeconds: value || 0 })} />
                        </div>
                        <BooleanField label="同步音频" value={profile.generateAudio} disabled={disabled} onChange={(generateAudio) => update({ generateAudio })} />
                    </CapabilityGroup>

                    <CapabilityGroup title="通用限制" description="不属于单一媒体类型的请求与输出约束">
                        <div className="grid gap-3 sm:grid-cols-2">
                            <NumberField label="提示词最大字符数" value={profile.references.promptMaxChars} min={1} disabled={disabled} onChange={(value) => updateReferences({ promptMaxChars: value || 1 })} />
                            <BooleanField label="水印" value={profile.watermark} disabled={disabled} onChange={(watermark) => update({ watermark })} />
                        </div>
                    </CapabilityGroup>
                </>
            ) : null}
        </div>
    );
}

function TextCapabilityEditor({ value, onChange, protocol, disabled, section }: Pick<Props, "value" | "onChange" | "protocol" | "disabled" | "section">) {
    const profile = normalizeModelCapabilityConfig(value || defaultModelCapabilityConfig(protocol)).text!;
    const update = (patch: Partial<TextCapabilityConfig>) => {
        onChange?.({ version: 1, text: { ...profile, ...patch } });
    };
    const updateReferences = (patch: Partial<TextCapabilityConfig["references"]>) => {
        update({ references: { ...profile.references, ...patch } });
    };
    // 视频识别是否开启只看 maxVideos > 0：路由、能力校验和模型标签都读这一个值，不再另存布尔值。
    const videoUnderstanding = profile.references.maxVideos > 0;
    const videoFields = (
        <>
            <Checkbox
                className="admin-capability-video-toggle items-start"
                checked={videoUnderstanding}
                disabled={Boolean(disabled)}
                onChange={(event) => updateReferences({ maxVideos: event.target.checked ? Math.max(1, profile.references.maxVideos) : 0 })}
            >
                <span className="grid gap-0.5">
                    <span className="text-xs font-medium">支持视频识别</span>
                    <span className="text-[var(--fs-tiny)] leading-5 text-foreground/45">勾选后该模型可接收参考视频（例如 Qwen3.8-Max-0902）；不勾选时不会把视频发给该模型。</span>
                </span>
            </Checkbox>
            {videoUnderstanding ? (
                <>
                    <NumberField label="最多识别视频数" value={profile.references.maxVideos} min={1} max={100} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ maxVideos: Math.max(1, next || 1) })} />
                    <NumberField label="单个视频上限 MB" value={bytesToMB(profile.references.maxVideoBytes)} min={0} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ maxVideoBytes: mbToBytes(next) })} />
                </>
            ) : null}
        </>
    );

    if (section === "protocol") {
        return (
            <div className="admin-capability-editor space-y-3 rounded-md bg-muted/20 p-3">
                <CapabilityGroup title="输出方式" description="控制向上游文本模型请求的响应方式。">
                    <ParameterField
                        label="SSE 流式输出"
                        description="启用后发送 stream=true，并实时推送文本增量；关闭时等待完整 JSON 响应。"
                        supported={profile.streaming !== false}
                        disabled={Boolean(disabled)}
                        onChange={(streaming) => update({ streaming })}
                    />
                </CapabilityGroup>
                <TextThinkingEditor value={profile.thinking} disabled={Boolean(disabled)} onChange={(thinking) => update({ thinking })} />
            </div>
        );
    }

    if (section === "references") {
        const contextWindowFields = (
            <CapabilityGroup title="上下文能力" description="这是上游文本模型的能力合同，决定 Agent 本轮可保留的输入预算；不会改变运行时 checkpoint 的持久化上限。">
                <div className="grid gap-3 sm:grid-cols-2">
                    <NumberField label="上下文窗口 Token" value={profile.contextWindowTokens} min={4_096} max={10_000_000} disabled={Boolean(disabled)} onChange={(next) => update({ contextWindowTokens: next || 4_096 })} />
                    <NumberField label="最大输出 Token" value={profile.maxOutputTokens} min={256} max={1_000_000} disabled={Boolean(disabled)} onChange={(next) => update({ maxOutputTokens: next || 256 })} />
                </div>
            </CapabilityGroup>
        );
        return (
            <div className="admin-capability-reference-editor">
                {contextWindowFields}
                <div className="admin-capability-reference-grid is-three">
                    <ReferenceCard title="图片识别" description="0 表示不支持识图；大于 0 时模型列表显示「图×N」">
                        <NumberField label="最多识别图片数" value={profile.references.maxImages} min={0} max={100} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ maxImages: next || 0 })} />
                        <NumberField label="单张图片上限 MB" value={bytesToMB(profile.references.maxImageBytes)} min={0} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ maxImageBytes: mbToBytes(next) })} />
                    </ReferenceCard>
                    <ReferenceCard title="视频识别" description="默认关闭；开启后模型列表显示「视×N」">
                        {videoFields}
                    </ReferenceCard>
                    <ReferenceCard title="通用限制" description="所有文本请求共用的基础约束">
                        <NumberField label="提示词最大字符数" value={profile.references.promptMaxChars} min={1} max={1_000_000} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ promptMaxChars: next || 1 })} />
                    </ReferenceCard>
                </div>
            </div>
        );
    }

    return (
        <div className="admin-capability-editor space-y-3 rounded-md bg-muted/20 p-3">
            <div>
                <div className="text-sm font-medium">文本理解能力</div>
                <div className="mt-0.5 text-[var(--fs-tiny)] text-foreground/48">默认不假设支持图片或视频，只有明确配置后相关请求才会进入该模型。</div>
            </div>
            <CapabilityGroup title="上下文能力" description="这是上游文本模型的能力合同，决定 Agent 本轮可保留的输入预算；不会改变运行时 checkpoint 的持久化上限。">
                <div className="grid gap-3 sm:grid-cols-2">
                    <NumberField label="上下文窗口 Token" value={profile.contextWindowTokens} min={4_096} max={10_000_000} disabled={Boolean(disabled)} onChange={(next) => update({ contextWindowTokens: next || 4_096 })} />
                    <NumberField label="最大输出 Token" value={profile.maxOutputTokens} min={256} max={1_000_000} disabled={Boolean(disabled)} onChange={(next) => update({ maxOutputTokens: next || 256 })} />
                </div>
            </CapabilityGroup>
            <CapabilityGroup title="图片识别" description="0 表示不支持识图；大于 0 时模型列表显示「图×N」">
                <div className="grid gap-3 sm:grid-cols-2">
                    <NumberField label="最多识别图片数" value={profile.references.maxImages} min={0} max={100} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ maxImages: next || 0 })} />
                    <NumberField label="单张图片上限 MB" value={bytesToMB(profile.references.maxImageBytes)} min={0} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ maxImageBytes: mbToBytes(next) })} />
                </div>
            </CapabilityGroup>
            <CapabilityGroup title="视频识别" description="默认关闭；开启后模型列表显示「视×N」">
                <div className="grid gap-3 sm:grid-cols-2">{videoFields}</div>
            </CapabilityGroup>
            <CapabilityGroup title="通用限制" description="所有文本请求共用的基础约束">
                <NumberField label="提示词最大字符数" value={profile.references.promptMaxChars} min={1} max={1_000_000} disabled={Boolean(disabled)} onChange={(next) => updateReferences({ promptMaxChars: next || 1 })} />
            </CapabilityGroup>
        </div>
    );
}

function ImageCapabilityEditor({
    value,
    onChange,
    protocol,
    model,
    imageParameters,
    disabled,
    templateEditing,
    section,
}: Required<Pick<Props, "model" | "disabled">> & Pick<Props, "value" | "onChange" | "protocol" | "section" | "imageParameters" | "templateEditing">) {
    const stored = normalizeModelCapabilityConfig(value || { version: 1, image: defaultImageCapabilityConfig(protocol, model) }).image!;
    const profile = imageParameters ? resolveImageParameters(stored, imageParameters, model, protocol) : stored;
    const update = (patch: Partial<ImageCapabilityConfig>) => onChange?.({ version: 1, image: { ...profile, ...patch } });
    const updateReferences = (patch: Partial<ImageCapabilityConfig["references"]>) => update({ references: { ...profile.references, ...patch } });
    const updateSize = (patch: Partial<ImageCapabilityConfig["size"]>) => update({ size: { ...profile.size, ...patch } });
    const updateQuality = (patch: Partial<ImageCapabilityConfig["quality"]>) => update({ quality: { ...profile.quality, ...patch } });

    if (section !== "references" && profile.parameters) {
        // 模板声明的是可编辑范围，不能反过来成为编辑器的固定上限。
        // 只使用参数身份和类型；实际协议的约束留到目标模型应用/保存时检查。
        const definitions = templateEditing ? profile.parameters.map(({ name, label, type, binding, encoding, pricing, description }) => ({ name, label, type, binding, encoding, pricing, description })) : imageParameters || profile.parameters;
        const size = profile.parameters.find((p) => p.name === "size");
        return (
            <div className="space-y-4">
                <ImageParameterSchemaEditor
                    definitions={definitions}
                    parameters={profile.parameters.filter((p) => p.name === "imageResolution")}
                    disabled={disabled}
                    onChange={(parameters) =>
                        onChange?.({
                            version: 1,
                            image: updateImageParameterSchema(
                                profile,
                                profile.parameters!.map((p) => parameters.find((next) => next.name === p.name) || p),
                                definitions,
                                protocol,
                            ),
                        })
                    }
                />
                {size ? <ImageParameterSizeEditor profile={profile} protocol={protocol} definition={definitions.find((p) => p.name === "size") || size} disabled={disabled} onChange={(image) => onChange?.({ version: 1, image })} /> : null}
                <ImageParameterSchemaEditor
                    definitions={definitions}
                    parameters={profile.parameters.filter((p) => p.name !== "size" && p.name !== "imageResolution")}
                    disabled={disabled}
                    onChange={(parameters) =>
                        onChange?.({
                            version: 1,
                            image: updateImageParameterSchema(
                                profile,
                                profile.parameters!.map((p) => parameters.find((next) => next.name === p.name) || p),
                            ),
                        })
                    }
                />
                <ImageResponseFormatEditor value={profile.responseFormat} disabled={disabled} onChange={(responseFormat) => update({ responseFormat })} />
            </div>
        );
    }

    if (section === "references") {
        return (
            <div className="admin-capability-reference-editor">
                <div className="admin-capability-reference-grid is-two">
                    <ReferenceCard title="图片引用" description="参考图、文件大小与蒙版能力">
                        <NumberField label="最大参考图" value={profile.references.maxImages} min={0} disabled={disabled} onChange={(maxImages) => updateReferences({ maxImages: maxImages || 0 })} />
                        <NumberField label="单图上限 MB" value={bytesToMB(profile.references.maxImageBytes)} min={0} disabled={disabled} onChange={(maxImageBytes) => updateReferences({ maxImageBytes: mbToBytes(maxImageBytes) })} />
                        <ParameterField label="蒙版编辑" description="允许图片编辑接口提交 mask" supported={profile.references.maskSupported} disabled={disabled} onChange={(maskSupported) => updateReferences({ maskSupported })} />
                    </ReferenceCard>
                    <ReferenceCard title="通用限制" description="所有图片请求共用的基础约束">
                        <NumberField label="提示词最大字符数" value={profile.references.promptMaxChars} min={1} disabled={disabled} onChange={(promptMaxChars) => updateReferences({ promptMaxChars: promptMaxChars || 1 })} />
                    </ReferenceCard>
                </div>
            </div>
        );
    }

    if (section === "protocol") {
        return (
            <div className="admin-capability-protocol-editor admin-image-protocol-editor">
                <div className="admin-capability-protocol-grid admin-image-protocol-grid">
                    <ProtocolParameterCard step="01" title="尺寸参数" description="按分辨率配置可用画幅，直接点选或输入比例" className="admin-image-size-card">
                        <div className="admin-image-size-intro">
                            <SegmentedControl
                                block
                                disabled={disabled}
                                value={profile.size.parameter}
                                options={[
                                    { label: "不发送", value: "none" },
                                    { label: "size", value: "size" },
                                    { label: "aspect_ratio", value: "aspect_ratio" },
                                ]}
                                onChange={(value) => {
                                    const parameter = value as ImageCapabilityConfig["size"]["parameter"];
                                    updateSize(
                                        parameter === "none"
                                            ? { parameter, values: [], presets: undefined, default: "auto", allowCustom: false }
                                            : imageSizeConfigWithPresets({ ...profile, size: { ...profile.size, parameter } }, imageSizePresets(profile)),
                                    );
                                }}
                            />
                            <ImageSizeHelp />
                        </div>
                        {profile.size.parameter !== "none" ? (
                            <>
                                <ImageSizePresetsEditor profile={profile} disabled={disabled} onChange={updateSize} />
                                <ParameterField label="允许自定义" description="允许支持值之外的尺寸" supported={profile.size.allowCustom} disabled={disabled} onChange={(allowCustom) => updateSize({ allowCustom })} />
                            </>
                        ) : null}
                    </ProtocolParameterCard>
                    <ProtocolParameterCard step="02" title="输出数量" description="设置单次生成图片数量">
                        <NumberField label="单次生成张数" value={profile.maxOutputs} min={1} disabled={disabled} onChange={(maxOutputs) => update({ maxOutputs: maxOutputs || 1 })} />
                    </ProtocolParameterCard>
                    <ProtocolParameterCard step="03" title="可选参数" description="控制质量、背景与响应格式">
                        <ParameterField label="图片质量" description="发送 quality 参数" supported={profile.quality.supported} disabled={disabled} onChange={(supported) => updateQuality({ supported })} />
                        {profile.quality.supported ? (
                            <div className="admin-capability-spec-grid">
                                <Field label="质量支持值">
                                    <Select
                                        mode="tags"
                                        className="admin-capability-tags w-full"
                                        disabled={disabled}
                                        value={profile.quality.values}
                                        tokenSeparators={[","]}
                                        placeholder="例如 auto, low, medium, high, 1k, 2k, 4k"
                                        onChange={(values) => updateQuality({ values, default: values.includes(profile.quality.default) ? profile.quality.default : values[0] || "auto" })}
                                    />
                                </Field>
                                <Field label="默认质量">
                                    <Select
                                        className="w-full"
                                        disabled={disabled}
                                        value={profile.quality.default}
                                        options={profile.quality.values.map((item) => ({ label: item, value: item }))}
                                        onChange={(defaultValue) => updateQuality({ default: defaultValue })}
                                    />
                                </Field>
                            </div>
                        ) : null}
                        <BooleanField label="透明背景" value={profile.transparentBackground} disabled={disabled} onChange={(transparentBackground) => update({ transparentBackground })} />
                        <ImageResponseFormatEditor value={profile.responseFormat} disabled={disabled} onChange={(responseFormat) => update({ responseFormat })} />
                        <ParameterField label="output_format" description="发送 PNG 输出格式" supported={profile.outputFormat.supported} disabled={disabled} onChange={(supported) => update({ outputFormat: { supported } })} />
                    </ProtocolParameterCard>
                </div>
            </div>
        );
    }

    return (
        <div className="admin-capability-editor space-y-3 rounded-md bg-muted/10 p-3">
            <div className="admin-capability-editor-heading flex flex-wrap items-start justify-between gap-2">
                <div>
                    <div className="text-sm font-medium">图片能力参数</div>
                    <div className="mt-0.5 text-[var(--fs-tiny)] text-foreground/48">生成界面和后端请求都会按此处裁剪参数</div>
                </div>
                <span className="text-[var(--fs-tiny)] text-foreground/40">当前模型独立生效</span>
            </div>

            <CapabilityGroup title="图片" description="参考图、蒙版与图片输入约束">
                <div className="grid gap-3 sm:grid-cols-2">
                    <NumberField label="最大参考图" value={profile.references.maxImages} min={0} disabled={disabled} onChange={(maxImages) => updateReferences({ maxImages: maxImages || 0 })} />
                    <NumberField label="单图上限 MB" value={bytesToMB(profile.references.maxImageBytes)} min={0} disabled={disabled} onChange={(maxImageBytes) => updateReferences({ maxImageBytes: mbToBytes(maxImageBytes) })} />
                </div>
                <ParameterField label="蒙版编辑" description="允许调用图片编辑接口并提交 mask" supported={profile.references.maskSupported} disabled={disabled} onChange={(maskSupported) => updateReferences({ maskSupported })} />
            </CapabilityGroup>

            <CapabilityGroup title="输出规格" description="单次生成数量、尺寸参数与默认值">
                <CapabilityBlock title="生成数量">
                    <NumberField label="单次生成张数" value={profile.maxOutputs} min={1} disabled={disabled} onChange={(maxOutputs) => update({ maxOutputs: maxOutputs || 1 })} />
                </CapabilityBlock>
                <CapabilityBlock title="尺寸参数">
                    <ImageSizeHelp />
                    <SegmentedControl
                        block
                        disabled={disabled}
                        value={profile.size.parameter}
                        options={[
                            { label: "不发送", value: "none" },
                            { label: "size", value: "size" },
                            { label: "aspect_ratio", value: "aspect_ratio" },
                        ]}
                        onChange={(value) => {
                            const parameter = value as ImageCapabilityConfig["size"]["parameter"];
                            updateSize(
                                parameter === "none" ? { parameter, values: [], presets: undefined, default: "auto", allowCustom: false } : imageSizeConfigWithPresets({ ...profile, size: { ...profile.size, parameter } }, imageSizePresets(profile)),
                            );
                        }}
                    />
                    {profile.size.parameter !== "none" ? (
                        <>
                            <ImageSizePresetsEditor profile={profile} disabled={disabled} onChange={updateSize} />
                            <ParameterField label="允许自定义" description="允许用户输入支持值之外的尺寸" supported={profile.size.allowCustom} disabled={disabled} onChange={(allowCustom) => updateSize({ allowCustom })} />
                        </>
                    ) : null}
                </CapabilityBlock>
            </CapabilityGroup>

            <CapabilityGroup title="可选参数" description="质量、背景与响应格式等非必填能力">
                <ParameterField label="图片质量" description="发送 quality 参数" supported={profile.quality.supported} disabled={disabled} onChange={(supported) => updateQuality({ supported })} />
                {profile.quality.supported ? (
                    <div className="grid gap-3 sm:grid-cols-2">
                        <Field label="质量支持值">
                            <Select
                                mode="tags"
                                className="admin-capability-tags w-full"
                                disabled={disabled}
                                value={profile.quality.values}
                                tokenSeparators={[","]}
                                placeholder="例如 auto, low, medium, high, 1k, 2k, 4k"
                                onChange={(values) => updateQuality({ values, default: values.includes(profile.quality.default) ? profile.quality.default : values[0] || "auto" })}
                            />
                        </Field>
                        <Field label="默认质量">
                            <Select
                                className="w-full"
                                disabled={disabled}
                                value={profile.quality.default}
                                options={profile.quality.values.map((item) => ({ label: item, value: item }))}
                                onChange={(defaultValue) => updateQuality({ default: defaultValue })}
                            />
                        </Field>
                    </div>
                ) : null}
                <BooleanField label="透明背景" value={profile.transparentBackground} disabled={disabled} onChange={(transparentBackground) => update({ transparentBackground })} />
                <div className="grid gap-3 sm:grid-cols-2">
                    <ImageResponseFormatEditor value={profile.responseFormat} disabled={disabled} onChange={(responseFormat) => update({ responseFormat })} />
                    <ParameterField label="output_format" description="发送 PNG 输出格式" supported={profile.outputFormat.supported} disabled={disabled} onChange={(supported) => update({ outputFormat: { supported } })} />
                </div>
            </CapabilityGroup>

            <CapabilityGroup title="通用限制" description="所有图片请求共用的基础约束">
                <NumberField label="提示词最大字符数" value={profile.references.promptMaxChars} min={1} disabled={disabled} onChange={(promptMaxChars) => updateReferences({ promptMaxChars: promptMaxChars || 1 })} />
            </CapabilityGroup>
        </div>
    );
}

const thinkingModeOptions: Array<{ label: string; value: ThinkingMode }> = [
    { label: "不支持", value: "none" },
    { label: "开关", value: "toggle" },
    { label: "分档", value: "levels" },
    { label: "必须思考", value: "always" },
];

const thinkingSwitchOptions: Array<{ label: string; value: ThinkingSwitchKind }> = [
    { label: "不能关闭（不写开关）", value: "none" },
    { label: "关闭时省略思考字段", value: "omit" },
    { label: "effort = none", value: "effort-none" },
    { label: "enable_thinking = true / false", value: "enable-flag" },
    { label: "thinking.type = 开启值 / disabled", value: "thinking-type" },
    { label: "预算 = 0", value: "budget-zero" },
];
const thinkingIntensityOptions: Array<{ label: string; value: ThinkingIntensityKind }> = [
    { label: "只发开关（不发强度）", value: "none" },
    { label: "effort 枚举", value: "effort" },
    { label: "Token 预算", value: "budget" },
    { label: "Gemini thinkingLevel", value: "gemini-level" },
    { label: "模型名后缀", value: "model-suffix" },
];
const thinkingIntensityFields = {
    effort: ["reasoning_effort", "reasoning.effort", "output_config.effort"],
    budget: ["thinking_budget", "reasoning.max_tokens", "thinking.budget_tokens", "generationConfig.thinkingConfig.thinkingBudget"],
};

// 预设只是起点；管理员可按真实型号修改档位、开关、上游取值和预算。
// 保存时后端按接口格式校验，预设展开后的完整配置随模型保存。
function TextThinkingEditor({ value, disabled, onChange }: { value?: TextThinkingConfig; disabled: boolean; onChange: (value: TextThinkingConfig | undefined) => void }) {
    const preset = THINKING_PRESETS.find((item) => item.id === value?.preset);
    const levels = value ? thinkingLevelsFor(value) : [];
    const enabledLevels = value?.mode === "always" ? THINKING_LEVELS.filter((level) => level !== "off") : THINKING_LEVELS;
    const setLevels = (next: ThinkingLevel[]) => {
        if (!value) return;
        onChange(withThinkingLevels(value, next));
    };
    return (
        <CapabilityGroup title="思考等级" description="未配置时沿用旧的开关行为（开启 = 标准档，Gemini 与插件自定义接口不发送思考参数）。">
            <Field label="预设">
                <Select
                    className="w-full"
                    allowClear
                    placeholder="未配置（沿用旧行为）"
                    disabled={disabled}
                    value={value?.preset || (value ? "custom" : undefined)}
                    options={[...THINKING_PRESETS.map((item) => ({ label: item.label, value: item.id })), { label: "自定义", value: "custom" }]}
                    onChange={(id?: string) =>
                        onChange(!id ? undefined : id === "custom" ? { ...(value || { mode: "levels", levels: ["off", "low", "medium", "high"], switch: { kind: "omit" }, intensity: { kind: "effort" } }), preset: undefined } : thinkingPresetConfig(id))
                    }
                />
            </Field>
            {preset ? <p className="text-[var(--fs-tiny)] leading-5 text-foreground/45">{preset.hint}</p> : null}
            {value ? (
                <>
                    <Field label="思考模式">
                        <SegmentedControl
                            block
                            disabled={disabled}
                            value={value.mode}
                            options={thinkingModeOptions}
                            onChange={(mode) => {
                                const next = withThinkingLevels(value, mode === "always" ? levels.filter((level) => level !== "off") : levels);
                                onChange({ ...next, mode: mode as ThinkingMode, switch: mode === "always" && next.switch.kind === "omit" ? { kind: "none" } : next.switch });
                            }}
                        />
                    </Field>
                    {value.mode !== "none" ? (
                        <>
                            <Field label="支持的档位">
                                <Select
                                    mode="multiple"
                                    className="w-full"
                                    disabled={disabled}
                                    value={levels}
                                    options={enabledLevels.map((level) => ({ label: THINKING_LEVEL_LABELS[level], value: level }))}
                                    onChange={(next: ThinkingLevel[]) => setLevels(next)}
                                />
                            </Field>
                            <Field label="默认档位">
                                <Select
                                    className="w-full"
                                    disabled={disabled}
                                    value={value.default || ""}
                                    options={[{ label: "不发送（交给上游默认）", value: "" }, ...levels.map((level) => ({ label: THINKING_LEVEL_LABELS[level], value: level }))]}
                                    onChange={(next: ThinkingLevel | "") => onChange({ ...value, default: next })}
                                />
                            </Field>
                            <details className="space-y-3">
                                <summary className="cursor-pointer text-xs text-foreground/60">高级协议映射</summary>
                                <p className="text-[var(--fs-tiny)] leading-5 text-foreground/45">按上游实际能力配置，保存时校验协议字段。仅配置该型号支持的档位；第三方渠道不保证支持整个系列的参数。</p>
                                <Field label="开关写法">
                                    <Select className="w-full" disabled={disabled} value={value.switch.kind} options={thinkingSwitchOptions} onChange={(kind: ThinkingSwitchKind) => onChange({ ...value, switch: { kind } })} />
                                </Field>
                                {value.switch.kind === "thinking-type" ? (
                                    <Field label="开启时 thinking.type">
                                        <Select
                                            className="w-full"
                                            disabled={disabled}
                                            value={value.switch.onValue || "enabled"}
                                            options={["enabled", "auto", "adaptive"].map((item) => ({ label: item, value: item }))}
                                            onChange={(onValue: string) => onChange({ ...value, switch: { ...value.switch, onValue } })}
                                        />
                                    </Field>
                                ) : null}
                                <Field label="强度写法">
                                    <Select className="w-full" disabled={disabled} value={value.intensity.kind} options={thinkingIntensityOptions} onChange={(kind: ThinkingIntensityKind) => onChange({ ...value, intensity: { kind } })} />
                                </Field>
                                {value.intensity.kind === "effort" || value.intensity.kind === "budget" ? (
                                    <Field label="写入字段">
                                        <Select
                                            className="w-full"
                                            disabled={disabled}
                                            value={value.intensity.field || ""}
                                            options={[{ label: "按接口格式自动选择", value: "" }, ...thinkingIntensityFields[value.intensity.kind].map((field) => ({ label: field, value: field }))]}
                                            onChange={(field: string) => onChange({ ...value, intensity: { ...value.intensity, field } })}
                                        />
                                    </Field>
                                ) : null}
                                {value.intensity.kind === "none"
                                    ? null
                                    : levels
                                          .filter((level) => level !== "off")
                                          .map((level) => (
                                              <Field key={level} label={`${THINKING_LEVEL_LABELS[level]} · ${value.intensity.kind === "budget" ? "Token 预算" : value.intensity.kind === "model-suffix" ? "模型名后缀" : "上游取值"}`}>
                                                  {value.intensity.kind === "budget" ? (
                                                      <InputNumber
                                                          className="w-full"
                                                          disabled={disabled}
                                                          min={1024}
                                                          precision={0}
                                                          placeholder="留空按本次输出上限比例计算"
                                                          value={value.intensity.budgets?.[level]}
                                                          onChange={(budget: number | null) => {
                                                              const budgets = { ...value.intensity.budgets };
                                                              if (budget === null) delete budgets[level];
                                                              else budgets[level] = budget;
                                                              onChange({ ...value, intensity: { ...value.intensity, budgets } });
                                                          }}
                                                      />
                                                  ) : (
                                                      <Input
                                                          disabled={disabled}
                                                          placeholder={value.intensity.kind === "model-suffix" ? "如 -thinking（必填）" : level}
                                                          value={value.intensity.values?.[level] || ""}
                                                          onChange={(event) => {
                                                              const values = { ...value.intensity.values };
                                                              const wireValue = event.target.value.trim();
                                                              if (wireValue) values[level] = wireValue;
                                                              else delete values[level];
                                                              onChange({ ...value, intensity: { ...value.intensity, values } });
                                                          }}
                                                      />
                                                  )}
                                              </Field>
                                          ))}
                            </details>
                        </>
                    ) : null}
                </>
            ) : null}
        </CapabilityGroup>
    );
}

function CapabilityGroup({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
    return (
        <details open className="admin-capability-group rounded-lg bg-muted/10 p-3">
            <summary className="cursor-pointer list-none pr-5">
                <span className="admin-capability-group-title block text-xs font-semibold text-foreground/70">{title}</span>
                {description ? <span className="admin-capability-group-description mt-0.5 block text-[var(--fs-tiny)] font-normal text-foreground/45">{description}</span> : null}
            </summary>
            <div className="mt-3 space-y-2">{children}</div>
        </details>
    );
}

function CapabilityBlock({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="admin-capability-block">
            <div className="admin-capability-block-title">{title}</div>
            <div className="space-y-2">{children}</div>
        </section>
    );
}

function ReferenceCard({ title, description, children }: { title: string; description: string; children: ReactNode }) {
    return (
        <section className="admin-capability-reference-card">
            <header className="admin-capability-reference-card-heading">
                <h3>{title}</h3>
                <p>{description}</p>
            </header>
            <div className="admin-capability-reference-fields">{children}</div>
        </section>
    );
}

function ProtocolParameterCard({ step, title, description, children, className = "" }: { step: string; title: string; description: string; children: ReactNode; className?: string }) {
    return (
        <section className={`admin-capability-protocol-card ${className}`}>
            <header className="admin-capability-protocol-card-heading">
                <span>{step}</span>
                <div>
                    <h3>{title}</h3>
                    <p>{description}</p>
                </div>
            </header>
            <div className="admin-capability-protocol-fields">{children}</div>
        </section>
    );
}

function AutoDLScreenSpecFields({ profile, workflow, disabled, onChange }: { profile: VideoCapabilityConfig; workflow?: ModelProtocolWorkflow; disabled: boolean; onChange: (profile: VideoCapabilityConfig) => void }) {
    if (!profile.fixedScreenSpec?.resolutions.length) {
        return <p className="text-[var(--fs-label)] text-foreground/60">未读取到 AutoDL 插件的分辨率预设，请刷新页面重新加载协议目录；仍出现时请更新 AutoDL 插件到 2.4.0 及以上。</p>;
    }
    // 预设来自插件；管理员可输入上游工作流支持的其他分辨率标签。
    const options = cleanVideoScreenSpecValues([...profile.fixedScreenSpec.resolutions, ...profile.resolutions]);
    return (
        <div className="admin-capability-spec-grid">
            <Field label="输出分辨率">
                <Select
                    ariaLabel="输出分辨率"
                    mode="tags"
                    className="admin-capability-tags w-full"
                    disabled={disabled}
                    value={profile.resolutions}
                    placeholder="选择预设或输入分辨率后回车"
                    tokenSeparators={[",", "，"]}
                    options={options.map((item) => ({ label: item, value: item }))}
                    onChange={(values: string[]) => {
                        const resolutions = cleanVideoScreenSpecValues(values);
                        const defaultResolution = resolutions.includes(profile.defaultResolution) ? profile.defaultResolution : resolutions[0] || "";
                        onChange(updateWorkflowVideoScreenSpec(profile, workflow, { resolutions, defaultResolution }));
                    }}
                />
            </Field>
            <Field label="默认分辨率">
                <Select
                    ariaLabel="默认分辨率"
                    className="w-full"
                    disabled={disabled}
                    value={profile.defaultResolution || undefined}
                    options={profile.resolutions.map((item) => ({ label: item, value: item }))}
                    onChange={(defaultResolution: string) => onChange(updateWorkflowVideoScreenSpec(profile, workflow, { defaultResolution }))}
                />
            </Field>
        </div>
    );
}

function Field({ label, children }: { label: string; children: ReactNode }) {
    return (
        <label className="block min-w-0">
            <span className="mb-1 block text-[var(--fs-tiny)] text-foreground/48">{label}</span>
            {children}
        </label>
    );
}

function NumberField({ label, value, min, max, disabled, onChange }: { label: string; value?: number; min: number; max?: number; disabled: boolean; onChange: (value: number | null) => void }) {
    return (
        <label className="admin-capability-number-field block min-w-0">
            <span className="admin-capability-field-label mb-2 block text-xs text-foreground/62">{label}</span>
            <InputNumber className="w-full" disabled={disabled} min={min} max={max} precision={0} value={value} onChange={onChange} />
        </label>
    );
}

function BooleanField({ label, value, disabled, onChange }: { label: string; value: { supported: boolean; default: boolean }; disabled: boolean; onChange: (value: { supported: boolean; default: boolean }) => void }) {
    return (
        <div className="admin-capability-boolean-field flex items-center justify-between gap-3 rounded-md border border-border/60 px-3 py-2">
            <div className="min-w-0">
                <div className="text-xs font-medium">{label}</div>
                <div className="text-[var(--fs-tiny)] text-foreground/45">可发送参数与默认值</div>
            </div>
            <div className="flex shrink-0 items-center gap-3">
                <label className="grid justify-items-center gap-1 text-[var(--fs-tiny)] text-foreground/45">
                    <span>支持</span>
                    <Switch aria-label={`${label}支持`} size="sm" disabled={disabled} checked={value.supported} onChange={(supported) => onChange({ ...value, supported })} />
                </label>
                <label className="grid justify-items-center gap-1 text-[var(--fs-tiny)] text-foreground/45">
                    <span>默认</span>
                    <Switch aria-label={`${label}默认值`} size="sm" disabled={disabled || !value.supported} checked={value.default} onChange={(defaultValue) => onChange({ ...value, default: defaultValue })} />
                </label>
            </div>
        </div>
    );
}

function ParameterField({ label, description, supported, disabled, onChange }: { label: string; description: string; supported: boolean; disabled: boolean; onChange: (supported: boolean) => void }) {
    return (
        <div className="admin-capability-parameter-field flex min-h-12 items-center justify-between gap-3 rounded-md border border-border/60 px-3 py-2">
            <div className="min-w-0">
                <div className="break-all text-xs font-medium">{label}</div>
                <div className="mt-0.5 text-[var(--fs-tiny)] leading-5 text-foreground/45">{description}</div>
            </div>
            <label className="grid shrink-0 justify-items-center gap-1 text-[var(--fs-tiny)] text-foreground/45">
                <span>支持</span>
                <Switch aria-label={`${label}支持`} size="sm" disabled={disabled} checked={supported} onChange={onChange} />
            </label>
        </div>
    );
}

function ImageResponseFormatEditor({ value, disabled, onChange }: { value: ImageCapabilityConfig["responseFormat"]; disabled: boolean; onChange: (value: ImageCapabilityConfig["responseFormat"]) => void }) {
    const defaultValue: ImageResponseFormat = value.default || "auto";
    return (
        <div className="admin-image-response-format-editor space-y-2">
            <ParameterField label="response_format" description="是否向上游发送响应格式；关闭后由上游自动决定" supported={value.supported} disabled={disabled} onChange={(supported) => onChange({ supported, default: supported ? defaultValue : "auto" })} />
            {value.supported ? (
                <Field label="默认响应格式">
                    <SegmentedControl
                        block
                        disabled={disabled}
                        value={defaultValue}
                        options={[
                            { label: "自动", value: "auto" },
                            { label: "Base64", value: "b64_json" },
                            { label: "URL", value: "url" },
                        ]}
                        onChange={(next) => onChange({ supported: true, default: next as ImageResponseFormat })}
                    />
                </Field>
            ) : null}
        </div>
    );
}

function bytesToMB(value: number) {
    return value ? Math.round((value / (1024 * 1024)) * 10) / 10 : 0;
}

function mbToBytes(value: number | null) {
    return Math.max(0, Math.round(Number(value || 0) * 1024 * 1024));
}

function parseIntegerList(value: string) {
    return Array.from(
        new Set(
            value
                .split(",")
                .map((item) => Number(item.trim()))
                .filter((item) => Number.isInteger(item) && item > 0),
        ),
    ).sort((left, right) => left - right);
}
