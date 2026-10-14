import { Button, ColorPicker, Form, Input, Select } from "antd";
import { Plus, Trash2 } from "lucide-react";

import {
    MAX_PLAN_TAGS,
    PLAN_TAG_CUSTOM_VALUE,
    PLAN_TAG_PRESETS,
    planTagDotStyle,
    type PlanTagDraft,
} from "./plan-editor-form";

const DEFAULT_CUSTOM_FG = "#334155";
const DEFAULT_CUSTOM_BG = "#e2e8f0";

const presetOptions = [
    ...PLAN_TAG_PRESETS.map((preset) => ({
        value: preset.value,
        label: (
            <span className="inline-flex items-center gap-1.5">
                <span className="inline-block size-2.5 rounded-full" style={{ backgroundColor: preset.bg, borderBottom: `2px solid ${preset.fg}` }} />
                {preset.label}
            </span>
        ),
    })),
    { value: PLAN_TAG_CUSTOM_VALUE, label: "自定义" },
];

export function PlanTagsEditor({ disabled }: { disabled?: boolean }) {
    const form = Form.useFormInstance();
    const tags: PlanTagDraft[] = Form.useWatch("tags", form) || [];
    return (
        <Form.Item
            label="套餐标签"
            extra={`最多 ${MAX_PLAN_TAGS} 个，每个 1–6 字；展示在套餐卡片与用户选购页，用于突出卖点。`}
        >
            <Form.List
                name="tags"
                rules={[
                    {
                        validator: async (_, value: PlanTagDraft[] = []) => {
                            if (value.length > MAX_PLAN_TAGS) throw new Error(`最多添加 ${MAX_PLAN_TAGS} 个标签`);
                            const texts = value.map((tag) => tag?.text?.trim()).filter(Boolean);
                            if (new Set(texts).size !== texts.length) throw new Error("标签文字不能重复");
                        },
                    },
                ]}
            >
                {(fields, { add, remove }, { errors }) => (
                    <div className="grid gap-2">
                        {fields.map(({ key, name }) => (
                            <PlanTagRow key={key} name={name} draft={tags[name]} disabled={disabled} onRemove={() => remove(name)} />
                        ))}
                        <Button type="dashed" icon={<Plus className="size-4" />} disabled={disabled || fields.length >= MAX_PLAN_TAGS} onClick={() => add({ text: "", preset: "teal" })}>
                            添加标签
                        </Button>
                        <Form.ErrorList errors={errors} />
                        {tags.some((tag) => tag?.text?.trim()) ? (
                            <div className="flex flex-wrap items-center gap-2">
                                <span className="text-xs text-foreground/60">展示预览</span>
                                {tags
                                    .filter((tag) => tag?.text?.trim())
                                    .map((tag, index) => {
                                        const style = planTagDotStyle(tag);
                                        return (
                                            <span key={index} className="rounded px-1.5 py-0.5 text-xs" style={{ color: style.color, backgroundColor: style.background }}>
                                                {tag.text.trim()}
                                            </span>
                                        );
                                    })}
                            </div>
                        ) : null}
                    </div>
                )}
            </Form.List>
        </Form.Item>
    );
}

function PlanTagRow({
    name,
    draft,
    disabled,
    onRemove,
}: {
    name: number;
    draft: PlanTagDraft | undefined;
    disabled?: boolean;
    onRemove: () => void;
}) {
    const form = Form.useFormInstance();
    const isCustom = draft?.preset === PLAN_TAG_CUSTOM_VALUE;
    return (
        <div className="flex flex-wrap items-start gap-2">
            <Form.Item
                name={[name, "text"]}
                className="mb-0 min-w-32 flex-1"
                rules={[
                    {
                        validator: async (_, value: string) => {
                            const length = Array.from(value?.trim() || "").length;
                            if (length < 1 || length > 6) throw new Error("标签文字须为 1–6 字");
                        },
                    },
                ]}
            >
                <Input aria-label={`标签 ${name + 1} 文字`} maxLength={6} placeholder="例如：限时特价、最受欢迎" disabled={disabled} />
            </Form.Item>
            <Form.Item name={[name, "preset"]} initialValue="teal" className="mb-0 w-32" rules={[{ required: true, message: "请选择颜色" }]}>
                <Select
                    aria-label={`标签 ${name + 1} 颜色`}
                    options={presetOptions}
                    disabled={disabled}
                    onChange={(value) => {
                        if (value === PLAN_TAG_CUSTOM_VALUE) {
                            form.setFieldsValue({
                                tags: form.getFieldValue("tags")?.map((tag: PlanTagDraft | undefined, index: number) =>
                                    index === name && !tag?.colorFg && !tag?.colorBg ? { ...tag, colorFg: DEFAULT_CUSTOM_FG, colorBg: DEFAULT_CUSTOM_BG } : tag,
                                ),
                            });
                        }
                    }}
                />
            </Form.Item>
            {isCustom ? (
                <>
                    <Form.Item
                        name={[name, "colorFg"]}
                        className="mb-0"
                        getValueFromEvent={(color: { toHexString: () => string }) => color.toHexString()}
                        rules={[{ required: true, message: "请选择字色" }]}
                    >
                        <ColorPicker aria-label={`标签 ${name + 1} 字色`} size="small" disabledAlpha showText disabled={disabled} />
                    </Form.Item>
                    <Form.Item
                        name={[name, "colorBg"]}
                        className="mb-0"
                        getValueFromEvent={(color: { toHexString: () => string }) => color.toHexString()}
                        rules={[{ required: true, message: "请选择背景色" }]}
                    >
                        <ColorPicker aria-label={`标签 ${name + 1} 背景色`} size="small" disabledAlpha showText disabled={disabled} />
                    </Form.Item>
                </>
            ) : null}
            <Button type="text" aria-label={`删除标签 ${name + 1}`} icon={<Trash2 className="size-4" />} disabled={disabled} onClick={onRemove} />
        </div>
    );
}
