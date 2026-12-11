import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { X } from "lucide-react";

import { ImageParameterInput } from "@/components/image-parameter-fields";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Select } from "@/components/ui/base/select";
import { AppModal } from "@/components/ui/product/app-modal";
import { imageUpscaleQuoteRequest, type ImageUpscaleParams } from "@/lib/canvas/canvas-image-upscale";
import { nodeReferenceImage } from "@/lib/canvas/canvas-project-generation";
import { IMAGE_UPSCALE_MODEL_PARAMETER, imageParameterAccepts, isImageUpscaleSizingParameter, type ImageParameter } from "@/lib/image-parameters";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { modelChannelLabel } from "@/lib/model-picker-groups";
import { modelQuoteDescription } from "@/lib/model-pricing";
import { quoteModel } from "@/services/api/logical-models";
import { modelDisplayName, modelOptionName, type AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import type { CanvasNodeData } from "@/types/canvas";

type FormProps = {
    config: AiConfig;
    models: string[];
    sourceAvailable: boolean;
    sourceDimensions?: { width: number; height: number };
    saved?: ImageUpscaleParams;
    running?: boolean;
    locked?: boolean;
    error?: string;
    onClose: () => void;
    onConfirm: (params: ImageUpscaleParams) => void;
};

function withFallbackSizingChoices(field: ImageParameter): ImageParameter {
    if (field.values?.length) return field;
    if (field.name === "scale" && (field.min !== undefined || field.max !== undefined || field.step !== undefined)) return field;

    const presets = field.name === "targetResolution" ? ["720p", "1080p", "2K", "4K"] : [2, 4];
    const choices = new Map<string, string | number>(presets.map((value) => [String(value).toLowerCase(), value] as const));
    if (typeof field.default === "number" || (typeof field.default === "string" && field.default.trim())) {
        choices.set(String(field.default).toLowerCase(), field.default);
    }
    return { ...field, values: [...choices.values()].filter((value) => imageParameterAccepts(field, value)) };
}

function defaultSizingSelection(fields: ImageParameter[]): ImageUpscaleParams["selection"] {
    for (const field of fields) {
        const preferred = field.name === "targetResolution" ? "1080p" : 2;
        const preferredChoice = field.values?.find((value) => String(value).toLowerCase() === String(preferred)) ?? preferred;
        const value = [field.default, preferredChoice, field.values?.[0], field.min].find((value): value is string | number => (typeof value === "number" || (typeof value === "string" && value.trim() !== "")) && imageParameterAccepts(field, value));
        if (value !== undefined) return { name: field.name, value };
    }
    return undefined;
}

export function CanvasImageUpscaleDialog({ node, ...props }: Pick<FormProps, "config" | "models" | "onClose" | "onConfirm"> & { node: CanvasNodeData }) {
    const width = node.metadata?.naturalWidth;
    const height = node.metadata?.naturalHeight;
    return <ImageUpscaleForm {...props} sourceAvailable={Boolean(nodeReferenceImage(node))} sourceDimensions={width && height ? { width, height } : undefined} />;
}

export function CanvasImageUpscalePanel(props: FormProps & { saved: ImageUpscaleParams }) {
    return <ImageUpscaleForm {...props} />;
}

function ImageUpscaleForm(props: FormProps) {
    const [selectedModel, setModel] = useState(props.saved?.model || props.models[0] || "");
    const model = props.saved || props.models.includes(selectedModel) ? selectedModel : props.models[0] || "";
    return <UpscaleEditor key={model} {...props} model={model} onModelChange={setModel} />;
}

function UpscaleEditor({ config, models, model, sourceAvailable, sourceDimensions, saved, running = false, locked = false, error, onModelChange, onClose, onConfirm }: FormProps & { model: string; onModelChange: (value: string) => void }) {
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const modelAvailable = models.includes(model);
    const savedForModel = saved?.model === model ? saved : undefined;
    const fields = modelAvailable ? (modelCapabilityConfigFor(config, model).image?.parameters ?? []) : [];
    const modelField = fields.find((field) => field.name === IMAGE_UPSCALE_MODEL_PARAMETER);
    const modelOptions = modelField?.values?.filter((value): value is string => typeof value === "string" && value.trim() !== "") ?? [];
    const defaultUpscaleModel = modelOptions.find((option) => option === modelField?.default) ?? modelOptions[0];
    const [upscaleModel, setModelChoice] = useState(() => (savedForModel ? savedForModel.upscaleModel : defaultUpscaleModel));
    const sizingFields = fields
        .filter((field) => isImageUpscaleSizingParameter(field.name))
        .sort((a, b) => Number(b.name === "targetResolution") - Number(a.name === "targetResolution"))
        .map(withFallbackSizingChoices);
    const [selection, setSelection] = useState(() => (savedForModel ? savedForModel.selection : defaultSizingSelection(sizingFields)));
    const selectedField = sizingFields.find((field) => field.name === selection?.name);
    const params = { model, upscaleModel, selection };
    const selectedValue = selection?.value;
    const sizingReady = selection ? selectedField && String(selection.value).trim() !== "" && imageParameterAccepts(selectedField, selection.value) : !sizingFields.length;
    const algorithmReady = upscaleModel ? modelOptions.includes(upscaleModel) : !modelField;
    const settingsReady = Boolean(modelAvailable && sizingReady && algorithmReady);
    const ready = sourceAvailable && settingsReady && !running && !locked;
    const request = imageUpscaleQuoteRequest(config, params);
    const quote = useQuery({
        queryKey: ["canvas-image-upscale-quote", request],
        queryFn: ({ signal }) => quoteModel(request, signal),
        enabled: creditsEnabled && ready,
        retry: false,
    });
    const quoteText = quote.data ? modelQuoteDescription(quote.data.quote) : quote.isError ? "暂无法获取积分报价" : "正在计算积分…";
    const choices = models.map((value) => ({ value, label: `${modelChannelLabel(config, value)}.${modelDisplayName(config, value)}` }));
    const disabled = running || locked;
    const quoteStatus = (
        <span className="text-xs text-muted-foreground" aria-live="polite">
            {creditsEnabled && ready ? quoteText : ""}
        </span>
    );
    const fieldsEditor = (
        <div className="grid grid-cols-[80px_minmax(0,1fr)] items-center gap-x-3 gap-y-4">
            {saved || models.length > 1 ? (
                <>
                    <span className="text-sm text-foreground/70">渠道与模型</span>
                    <Select
                        className="w-full"
                        ariaLabel="渠道与模型"
                        value={model}
                        disabled={disabled || !models.length}
                        onChange={onModelChange}
                        options={modelAvailable || !model ? choices : [{ value: model, label: modelOptionName(model), disabled: true }, ...choices]}
                    />
                </>
            ) : null}
            {modelOptions.length || upscaleModel ? (
                <>
                    <span className="text-sm text-foreground/70">模型选择</span>
                    <Select className="w-full" ariaLabel="模型选择" value={upscaleModel} disabled={disabled || !modelOptions.length} onChange={setModelChoice} options={modelOptions.map((value) => ({ value, label: value }))} />
                </>
            ) : null}
            {sizingFields.map((field) => {
                const isResolution = field.name === "targetResolution";
                const label = isResolution ? "目标分辨率" : field.label;
                const values = field.values ?? [];
                const value = selection?.name === field.name ? selectedValue : undefined;
                const select = (value: string | number | boolean | undefined) => setSelection(typeof value === "string" || typeof value === "number" ? { name: field.name, value } : undefined);
                return (
                    <div key={field.name} className="contents">
                        <span className="text-sm text-foreground/70">{label}</span>
                        {values.length ? (
                            <SegmentedControl
                                block
                                ariaLabel={label}
                                disabled={disabled}
                                value={value === undefined ? undefined : String(value)}
                                options={values.map((option) => ({ value: String(option), label: isResolution ? String(option).toUpperCase() : `${option}×` }))}
                                onChange={(value) => select(values.find((option) => String(option) === value))}
                            />
                        ) : (
                            <ImageParameterInput field={field} value={value} disabled={disabled} onChange={select} />
                        )}
                    </div>
                );
            })}
        </div>
    );

    if (saved) {
        const settingsError = !modelAvailable ? "上次使用的高清渠道已不可用，请重新选择" : !settingsReady ? "当前高清参数不可用，请重新选择" : "";
        const notice = !sourceAvailable ? "找不到图片高清的源图" : settingsError || error;
        return (
            <section aria-label="图片高清" className="flex flex-col gap-3 rounded-[var(--r-xl)] border border-border bg-surface-secondary p-3 shadow-[var(--shadow-lg)]">
                <div className="flex items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold">图片高清</h3>
                    <Button type="text" size="small" aria-label="关闭高清面板" icon={<X size={14} />} onClick={onClose} />
                </div>
                {fieldsEditor}
                {selection && !sizingReady ? <span className="text-xs text-muted-foreground">已选规格 {selection.name === "scale" ? `${selection.value}×` : selection.value}</span> : null}
                {notice ? (
                    <div role="alert" className="break-words text-xs text-muted-foreground">
                        {notice}
                    </div>
                ) : null}
                <div className="flex items-center justify-end gap-2">
                    {modelAvailable && !settingsReady ? (
                        <Button
                            type="text"
                            size="small"
                            disabled={disabled}
                            onClick={() => {
                                setModelChoice(defaultUpscaleModel);
                                setSelection(defaultSizingSelection(sizingFields));
                            }}
                        >
                            使用当前默认参数
                        </Button>
                    ) : null}
                    {quoteStatus}
                    <Button type="primary" size="small" loading={running} disabled={!ready} onClick={() => ready && onConfirm(params)}>
                        高清
                    </Button>
                </div>
            </section>
        );
    }

    return (
        <AppModal
            open
            centered
            title="图片高清"
            width={520}
            onCancel={onClose}
            cancelText="取消"
            okText="高清"
            okButtonProps={{ disabled: !ready }}
            onOk={() => ready && onConfirm(params)}
            footer={(_, { OkBtn, CancelBtn }) => (
                <div className="flex items-center justify-between gap-3">
                    {quoteStatus}
                    <div className="flex shrink-0 gap-2">
                        <CancelBtn />
                        <OkBtn />
                    </div>
                </div>
            )}
        >
            <p className="mb-4 text-sm text-muted-foreground">高清结果将保存为新的图片节点，原图保留。</p>
            {sourceDimensions ? (
                <div className="mb-5 text-xs">
                    <span className="rounded-full bg-surface-tertiary px-2 py-1 text-foreground/70">
                        {sourceDimensions.width} × {sourceDimensions.height}
                    </span>
                </div>
            ) : null}
            {fieldsEditor}
        </AppModal>
    );
}
