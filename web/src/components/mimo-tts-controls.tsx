import type { ReactNode } from "react";
import { Checkbox, Input, Radio, Select } from "antd";
import { audioFormatOptionsForConfig, audioVoiceOptionsForConfig, mimoTtsVariant, normalizeAudioFormatForConfig, normalizeAudioVoiceForConfig } from "@/lib/audio-generation";
import type { AiConfig } from "@/stores/use-config-store";

export type MimoTtsSettings = Pick<AiConfig, "audioVoice" | "audioFormat" | "audioInstructions" | "audioSinging">;

type MimoTtsControlsProps = {
    config: AiConfig;
    onChange: (patch: Partial<MimoTtsSettings>) => void;
    referenceControl?: ReactNode;
};

export function MimoTtsControls({ config, onChange, referenceControl }: MimoTtsControlsProps) {
    const variant = mimoTtsVariant(config);
    if (!variant) return null;
    const design = variant === "design";
    const instructionsLabel = design ? "声音设计描述" : "朗读风格（可选）";
    return (
        <div className="flex flex-col gap-3" aria-label="MiMo 语音参数">
            {variant === "preset" ? (
                <div className="flex flex-wrap items-end gap-3">
                    <label className="flex min-w-32 flex-col gap-1 text-xs">
                        音色
                        <Select aria-label="音色" value={normalizeAudioVoiceForConfig(config, config.audioVoice)} options={audioVoiceOptionsForConfig(config)} onChange={(audioVoice) => onChange({ audioVoice })} />
                    </label>
                    <Checkbox checked={config.audioSinging === true} onChange={(event) => onChange({ audioSinging: event.target.checked })}>
                        唱歌
                    </Checkbox>
                </div>
            ) : null}
            {variant === "clone" ? (
                <fieldset className="space-y-1">
                    <legend className="text-xs">参考音频（必填，WAV 或 MP3）</legend>
                    {referenceControl}
                </fieldset>
            ) : null}
            <fieldset className="space-y-1">
                <legend className="text-xs">音频格式</legend>
                <Radio.Group aria-label="音频格式" size="small" options={audioFormatOptionsForConfig(config)} value={normalizeAudioFormatForConfig(config, config.audioFormat)} onChange={(event) => onChange({ audioFormat: event.target.value })} />
            </fieldset>
            <label className="flex flex-col gap-1 text-xs">
                {instructionsLabel}
                {design ? "（必填）" : ""}
                <Input.TextArea
                    aria-label={instructionsLabel}
                    aria-required={design}
                    value={config.audioInstructions || ""}
                    autoSize={{ minRows: 2, maxRows: 4 }}
                    placeholder={design ? "例如：低沉温和的中年男性，咬字清晰，语速偏慢" : "例如：语气轻快，句尾稍作停顿"}
                    onChange={(event) => onChange({ audioInstructions: event.target.value })}
                />
            </label>
        </div>
    );
}
