import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { App, Button, Checkbox, Input, InputNumber, Segmented } from "antd";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { CanvasReferenceAudioPreview } from "./canvas-reference-audio-preview";
import { createClientUUID } from "@/lib/client-id";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { formatCredits } from "@/constant/credits";
import { resourceStorageKey, uploadResourceFile } from "@/services/api/resources";
import { waitForGenerationTask } from "@/services/api/task-center";
import { createVoice, saveVoiceRates, syncVoiceLibrary, type VoiceAction, type VoiceLibrary, type VoiceSelection } from "@/services/api/voice-library";

type LibraryProps = { selection: VoiceSelection; targetId: string; view: VoiceLibrary };
const actions = [
    { value: "design", label: "文字设计" },
    { value: "clone", label: "上传克隆" },
] as const;

export function VoiceLibraryDrawer({ selection, targetId, view, onClose, onSelect, selectedId }: LibraryProps & { onClose: () => void; onSelect: (id: string) => void; selectedId?: string }) {
    const client = useQueryClient();
    const { message } = App.useApp();
    const refresh = () => client.invalidateQueries({ queryKey: ["voice-profiles"] });
    const [tab, setTab] = useState<"list" | VoiceAction>("list");
    const sync = useMutation({
        mutationFn: () => syncVoiceLibrary(selection, targetId),
        onSuccess: async () => {
            await refresh();
            message.success("已核对待激活的音色");
        },
        onError: (error) => message.error(error.message),
    });
    const supported = actions.filter((item) => view.previewLimits?.[item.value]);
    return (
        <AppDrawer open size={448} title="音色库" onClose={onClose}>
            <section className="space-y-5 text-sm" data-canvas-no-zoom data-canvas-wheel-scroll onPointerDown={(event) => event.stopPropagation()} onClick={(event) => event.stopPropagation()}>
                <p className="text-xs opacity-75">{view.label} · 音色仅在当前渠道账号下可用</p>
                <Segmented block value={tab} onChange={setTab} options={[{ value: "list", label: "我的音色" }, ...supported]} />
                {tab === "list" ? (
                    <>
                        {view.profiles.length === 0 ? <p className="py-6 text-center opacity-75">还没有保存的音色。选择上方的创建方式开始。</p> : null}
                        {view.profiles.map((row) => (
                            <div key={row.id} className="flex items-center gap-3">
                                {row.sampleResourceId ? (
                                    <CanvasReferenceAudioPreview
                                        compact
                                        buttonOnly
                                        reference={{ id: "voice:" + row.id, nodeId: row.id, kind: "audio", label: row.name, title: row.name, active: true, storageKey: resourceStorageKey(row.sampleResourceId) }}
                                    />
                                ) : (
                                    <span className="text-xs opacity-70">无试听</span>
                                )}
                                <div className="min-w-0 flex-1">
                                    <p className="truncate font-medium" title={row.name}>
                                        {row.name}
                                    </p>
                                    <p className="text-xs opacity-70">
                                        {row.source === "clone" ? "克隆" : "设计"} · {row.expired ? "超过首次合成期限" : row.activateBefore ? new Date(row.activateBefore).toLocaleString() + " 前需首次合成" : "可用"}
                                    </p>
                                </div>
                                <Button size="small" aria-label={"选用音色 " + row.name} disabled={row.expired || row.id === selectedId} onClick={() => onSelect(row.id)}>
                                    {row.id === selectedId ? "已选用" : "选用"}
                                </Button>
                            </div>
                        ))}
                        {view.sync && view.profiles.some((row) => row.activateBefore) ? (
                            <Button block loading={sync.isPending} onClick={() => sync.mutate()}>
                                核对上游激活状态
                            </Button>
                        ) : null}
                    </>
                ) : (
                    <VoiceCreator key={tab} action={tab} selection={selection} view={view} targetId={targetId} onCompleted={() => setTab("list")} />
                )}
                {view.canSetRates && view.billing ? <VoicePricing selection={selection} view={view} targetId={targetId} /> : null}
            </section>
        </AppDrawer>
    );
}

function VoiceCreator({ selection, view, targetId, action, onCompleted }: LibraryProps & { action: VoiceAction; onCompleted: () => void }) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [name, setName] = useState("");
    const [description, setDescription] = useState("");
    const [previewText, setPreviewText] = useState("你好，欢迎来到影策。让我们一起听听这个故事。");
    const [file, setFile] = useState<File>();
    const [consent, setConsent] = useState(false);
    const [submissionId, setSubmissionId] = useState(createClientUUID);
    const limit = view.previewLimits?.[action];
    const sample = view.clone;
    const rate = view.billing ? view.rates[action] : 0;
    const create = useMutation({
        mutationFn: async () => {
            if (rate == null) throw new Error("请先配置积分价格");
            const session = captureUserSession();
            const base = { selection, targetId, submissionId, name, previewText, maxChargeMicrocredits: rate };
            if (action === "design") return createVoice({ ...base, action, description });
            if (!file || !sample || !consent) throw new Error("请选择已获授权的录音并确认");
            if (file.size > sample.maxBytes || !sample.formats.includes(file.name.split(".").pop()?.toLowerCase() || "")) throw new Error("录音格式或大小不符合要求");
            const resource = await uploadResourceFile(file, "audio", { fileName: file.name, idempotencyKey: submissionId, expectedUserId: session.userId, signal: session.signal });
            assertCurrentUserSession(session);
            return createVoice({ ...base, action, resourceId: resource.id, consent: true });
        },
        onSuccess: async ({ taskId }) => {
            message.info("音色任务已提交，可在任务中心查看进度");
            onCompleted();
            const task = await waitForGenerationTask(taskId);
            const result = JSON.parse(task.resultJson || "{}");
            if (result.previewError) message.warning(result.previewError);
            else message.success("音色已保存，请试听后选用");
        },
        onError: (error) => message.error(error.message),
        onSettled: () => client.invalidateQueries({ queryKey: ["voice-profiles"] }),
    });
    return (
        <form
            className="space-y-4"
            onChange={() => setSubmissionId(createClientUUID())}
            onSubmit={(event) => {
                event.preventDefault();
                if (!create.isPending) create.mutate();
            }}
        >
            <fieldset className="space-y-4" disabled={create.isPending}>
                <label className="grid gap-2">
                    音色名称
                    <Input required maxLength={160} placeholder="例如，纪录片旁白" value={name} onChange={(e) => setName(e.target.value)} />
                </label>
                {action === "design" ? (
                    <label className="grid gap-2">
                        声线描述
                        <Input.TextArea required rows={4} value={description} placeholder="沉稳的成年男声，音色温暖，语速舒缓，像在讲睡前故事" onChange={(e) => setDescription(e.target.value)} />
                    </label>
                ) : sample ? (
                    <>
                        <label className="grid gap-2">
                            录音样本
                            <input
                                type="file"
                                required
                                accept={sample.formats.map((format) => "." + format).join(",")}
                                onChange={(e) => {
                                    setFile(e.target.files?.[0]);
                                    setConsent(false);
                                }}
                            />
                            <span className="text-xs opacity-75">
                                {sample.formats.join("、")} · {sample.minSeconds} 至 {sample.maxSeconds} 秒 · 最大 {sample.maxBytes / 1024 / 1024} MB
                            </span>
                        </label>
                        <Checkbox checked={consent} onChange={(e) => setConsent(e.target.checked)}>
                            我有权克隆此声音，同意将录音保存到个人资源并发送至所选渠道的服务商。
                        </Checkbox>
                    </>
                ) : null}
                <label className="grid gap-2">
                    试听文本
                    <Input.TextArea required maxLength={limit} rows={3} value={previewText} onChange={(e) => setPreviewText(e.target.value)} />
                </label>
                {view.activationHours > 0 ? <p className="text-xs leading-5 opacity-75">创建后 {view.activationHours} 小时内需正式合成一次。试听不会激活音色，正式合成单独计费。</p> : null}
                {rate == null ? <p role="alert">管理员尚未设置此操作的积分价格。</p> : null}
                <Button htmlType="submit" block type="primary" loading={create.isPending} disabled={rate == null || !name.trim() || !previewText.trim() || (action === "clone" ? !file || !consent : !description.trim())}>
                    创建并保存{view.billing && rate != null ? " · 成功扣 " + formatCredits(rate) + " 积分" : ""}
                </Button>
            </fieldset>
        </form>
    );
}

function VoicePricing({ selection, targetId, view }: LibraryProps) {
    const { message } = App.useApp();
    const client = useQueryClient();
    const [rates, setRates] = useState(view.rates);
    const supported = actions.filter(({ value }) => view.previewLimits?.[value]);
    const save = useMutation({
        mutationFn: () => saveVoiceRates(selection, targetId, rates),
        onSuccess: async () => {
            await client.invalidateQueries({ queryKey: ["voice-profiles"] });
            message.success("已保存此渠道模型的音色价格");
        },
        onError: (error) => message.error(error.message),
    });
    return (
        <details className="space-y-3 text-xs">
            <summary className="cursor-pointer">管理员 · 设置本渠道模型每次创建所需积分</summary>
            {supported.map(({ value, label }) => (
                <label className="flex items-center justify-between" key={value}>
                    {label}
                    <InputNumber<number> min={0} precision={6} placeholder="未定价" value={rates[value] == null ? null : rates[value] / 1000000} onChange={(n) => setRates({ ...rates, [value]: n == null ? null : Math.round(n * 1000000) })} />
                </label>
            ))}
            <Button block disabled={supported.some(({ value }) => rates[value] == null)} onClick={() => save.mutate()} loading={save.isPending}>
                保存价格
            </Button>
        </details>
    );
}
