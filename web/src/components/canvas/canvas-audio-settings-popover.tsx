import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button, Select } from "antd";
import { useTranslation } from "react-i18next";
import { AudioSettingsPanel } from "@/components/audio-settings-panel";
import { audioFormatLabelForConfig, audioSpeedLabel, canvasAudioSource, normalizeAudioVoiceForConfig } from "@/lib/audio-generation";
import { getActiveUserScope } from "@/lib/user-scope";
import { workspaceTeamId } from "@/lib/workspace-routes";
import { getVoiceLibrary, type VoiceSelection } from "@/services/api/voice-library";
import { VoiceLibraryDrawer } from "./voice-library-drawer";
import { canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { logicalModelIDForConfig, resolveModelRequestConfig, type AiConfig } from "@/stores/use-config-store";
import { CanvasSettingsPopover, type CanvasSettingsPlacement } from "./canvas-settings-popover";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import type { CanvasAudioVoiceBinding } from "@/lib/canvas/canvas-audio-voice-bindings";

export type CanvasAudioSettingKey =
    | "audioMode"
    | "audioVoice"
    | "audioFormat"
    | "audioSpeed"
    | "audioLanguage"
    | "audioDialect"
    | "audioInstructions"
    | "audioEmotionControlMethod"
    | "audioEmotionRandom"
    | "audioEmotionHappy"
    | "audioEmotionAngry"
    | "audioEmotionSad"
    | "audioEmotionAfraid"
    | "audioEmotionDisgusted"
    | "audioEmotionMelancholic"
    | "audioEmotionSurprised"
    | "audioEmotionCalm";
type AudioPopoverProps = {
    config: AiConfig & { audioVoiceBindings?: CanvasAudioVoiceBinding[] };
    referenceAudioLabels?: string[];
    references?: CanvasResourceReference[];
    onBindingsChange?: (bindings: CanvasAudioVoiceBinding[]) => void;
    onConfigChange: (key: CanvasAudioSettingKey, value: string) => void;
    buttonClassName?: string;
    placement?: CanvasSettingsPlacement;
    autoAdjustOverflow?: boolean;
    getPopupContainer?: (triggerNode: HTMLElement) => HTMLElement;
};

function voiceSelection(config: AiConfig): VoiceSelection | undefined {
    if (workspaceTeamId) return;
    const logicalModelId = logicalModelIDForConfig(config);
    if (logicalModelId) return { logicalModelId };
    const { channelId, model } = resolveModelRequestConfig(config, config.model);
    if (channelId && model) return { channelId, model };
}

export function CanvasAudioSettingsPopover({ config, referenceAudioLabels = [], references, onBindingsChange, onConfigChange, ...popover }: AudioPopoverProps) {
    const { t } = useTranslation();
    const theme = canvasThemes[useActiveTheme()];
    const source = canvasAudioSource(config, referenceAudioLabels);
    const referenceVoice = source.mode === "unified_edit" && referenceAudioLabels.length > 0;
    const [open, setOpen] = useState(false);
    const [manager, setManager] = useState(false);
    const selection = source.mode === "tts" ? voiceSelection(config) : undefined;
    const value = normalizeAudioVoiceForConfig(config, config.audioVoice);
    const saved = value.startsWith("profile:");
    const library = useQuery({
        queryKey: ["voice-profiles", getActiveUserScope(), selection],
        queryFn: ({ signal }) => getVoiceLibrary(selection!, signal),
        enabled: !!selection && (open || manager || saved),
        staleTime: 30000,
        retry: false,
    });
    const view = library.data;
    const selected = view?.profiles.find((row) => "profile:" + row.id === value);
    const system = view?.system || {};
    const label = selected?.name || system[value];
    const parts = [label ? "音色：" + label : source.label, audioFormatLabelForConfig(config, config.audioFormat), ...(referenceVoice ? [] : [audioSpeedLabel(config.audioSpeed)])];
    const select = (key: string) => onConfigChange("audioVoice", key);
    let picker;
    if (selection && library.isPending) picker = <span className="text-xs">正在读取音色…</span>;
    else if (selection && library.isError)
        picker = (
            <div role="alert" className="text-xs">
                {library.error.message}{" "}
                <Button size="small" onClick={() => void library.refetch()}>
                    重试
                </Button>
            </div>
        );
    else if (view?.targetId)
        picker = (
            <>
                <div className="flex items-center gap-2">
                    <Select
                        className="min-w-0 flex-1"
                        aria-label="朗读音色"
                        showSearch={{ optionFilterProp: "label" }}
                        placeholder="选择音色"
                        value={label ? value : undefined}
                        onChange={select}
                        options={[
                            { label: "我的音色", options: view.profiles.map((row) => ({ value: "profile:" + row.id, label: row.name, disabled: row.expired })) },
                            { label: "系统音色", options: Object.entries(system).map(([value, label]) => ({ value, label })) },
                        ]}
                    />
                    <Button
                        onClick={() => {
                            setOpen(false);
                            setManager(true);
                        }}
                    >
                        管理音色
                    </Button>
                </div>
                <p className="text-xs" style={{ color: theme.node.muted }}>
                    {view.label} · 自定义音色仅限此渠道
                </p>
                {!label || selected?.expired ? (
                    <p className="text-xs" role="alert">
                        当前音色不可用，请重新选择。
                    </p>
                ) : null}
            </>
        );
    else if (saved)
        picker = (
            <Button size="small" onClick={() => select("")}>
                音色与模式或渠道不匹配，清除选择
            </Button>
        );
    return (
        <>
            <CanvasSettingsPopover {...popover} open={open} onOpenChange={setOpen} label={t("canvasA.audioSettings.label")} summary={parts.join(" · ")}>
                <AudioSettingsPanel
                    voicePicker={picker}
                    config={{ ...config, audioMode: source.mode }}
                    referenceAudioLabels={referenceAudioLabels}
                    references={references}
                    onBindingsChange={onBindingsChange}
                    onConfigChange={onConfigChange}
                    theme={theme}
                    className="space-y-4"
                />
            </CanvasSettingsPopover>
            {manager && selection && view?.targetId ? (
                <VoiceLibraryDrawer
                    key={view.targetId}
                    selection={selection}
                    view={view}
                    targetId={view.targetId}
                    selectedId={selected?.id}
                    onClose={() => setManager(false)}
                    onSelect={(id) => {
                        select("profile:" + id);
                        setManager(false);
                    }}
                />
            ) : null}
        </>
    );
}
