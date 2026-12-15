import { useState } from "react";
import { Link, useBeforeUnload, useBlocker } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Input, Spin } from "antd";
import { Globe, RadioTower, RefreshCw, Search, Video } from "lucide-react";

import { getEcommerceServices, removeEcommerceServiceKey, saveEcommerceServiceKey, testEcommerceService, type EcommerceProvider, type EcommerceServiceStatus } from "@/services/api/ecommerce-services";
import { AdminPageFrame } from "./components/admin-shell";
import { SettingsSectionCard } from "./components/admin-ui";
import { AdminModal } from "./ui/overlays";

const services = {
    sandbase: { title: "SandBase", description: "抖音爆款视频榜单和点赞趋势", icon: Video, test: "读取一页抖音榜单，结果不会写入榜单或启动自动采集。" },
    volc: { title: "火山引擎 · 豆包搜索", description: "剧本创作和商品详情的联网搜索", icon: Search, test: "使用固定关键词「电子商务」搜索一次，不会提交商品或剧本资料。" },
    brave: { title: "Brave Search", description: "剧本策划的近期平台资料检索", icon: Globe, test: "使用固定关键词「电子商务」检索一次，不会提交商品或剧本资料。" },
};
const sources = { environment: "服务器环境", admin: "后台配置", none: "未配置", draft: "新输入的密钥" };
type Action = "save" | "test" | "remove";

function ServiceKey({ status, draft, onChange, refresh }: { status: EcommerceServiceStatus; draft: string; onChange: (value: string) => void; refresh: () => Promise<EcommerceServiceStatus[] | undefined> }) {
    const { provider, source, hasEnvironment, unreadable } = status;
    const { title, description, icon: Icon, test } = services[provider];
    const [busy, setBusy] = useState<Action>();
    const [confirm, setConfirm] = useState<"test" | "remove">();
    const [feedback, setFeedback] = useState<{ type: "success" | "error"; text: string }>();
    const key = draft.trim();
    const canTest = draft ? Boolean(key) : source !== "none" && !unreadable;
    const afterRemoval = hasEnvironment ? "移除后将恢复服务器环境中的密钥。" : "服务器没有备用密钥，移除后该服务将无法使用。";
    async function run(action: Action) {
        if (busy) return;
        setBusy(action);
        setFeedback(undefined);
        try {
            if (action === "test") {
                const result = await testEcommerceService(provider, draft ? key : undefined);
                setFeedback({ type: "success", text: `${sources[result.source]}连通性测试通过，用时 ${result.elapsedMs} ms。${result.source === "draft" ? "新密钥尚未保存。" : ""}` });
                return;
            }
            if (action === "save") await saveEcommerceServiceKey(provider, key);
            else await removeEcommerceServiceKey(provider);
            onChange("");
            const updated = (await refresh())?.find((item) => item.provider === provider);
            const expected = action === "save" ? "admin" : hasEnvironment ? "environment" : "none";
            if (!updated || updated.source !== expected || updated.unreadable) throw new Error("操作已提交，未能核对生效状态，请刷新检查。");
            setFeedback({ type: "success", text: action === "save" ? "已保存，后续请求将使用后台密钥。" : hasEnvironment ? "已恢复服务器密钥。" : "后台密钥已移除。" });
        } catch (error) {
            setFeedback({ type: "error", text: error instanceof Error ? error.message : "服务请求失败，请检查连接" });
        } finally {
            setBusy(undefined);
            setConfirm(undefined);
        }
    }
    return (
        <SettingsSectionCard
            title={title}
            icon={<Icon className="size-4" aria-hidden="true" />}
            description={description}
            status={{ label: unreadable ? "后台密钥无法解密" : sources[source], color: unreadable ? "error" : source === "none" ? "warning" : "success" }}
        >
            <div className="grid min-w-0 gap-3 px-4 py-3">
                <div className="flex flex-wrap items-center gap-2">
                    <div className="min-w-0 flex-[1_1_240px] max-w-lg">
                        <Input
                            type="password"
                            aria-label={title + " 新密钥"}
                            autoComplete="new-password"
                            spellCheck={false}
                            allowClear
                            disabled={Boolean(busy)}
                            value={draft}
                            placeholder={source === "none" || unreadable ? "输入 API Key" : "输入新密钥替换，留空保留当前密钥"}
                            onChange={(e) => {
                                onChange(e.target.value);
                                setFeedback(undefined);
                            }}
                        />
                    </div>
                    <div className="flex flex-wrap gap-2">
                        <Button disabled={!canTest || Boolean(busy)} loading={busy === "test"} icon={<RadioTower className="size-4" aria-hidden="true" />} onClick={() => setConfirm("test")}>
                            {draft ? "测试新密钥" : "测试连接"}
                        </Button>
                        <Button type="primary" disabled={!key || Boolean(busy)} loading={busy === "save"} onClick={() => void run("save")}>
                            保存密钥
                        </Button>
                        {source === "admin" && (
                            <Button danger disabled={Boolean(busy || draft)} loading={busy === "remove"} onClick={() => setConfirm("remove")}>
                                移除配置
                            </Button>
                        )}
                    </div>
                </div>
                <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-[var(--admin-text-muted)]">
                    <span>{draft ? "新密钥尚未保存，测试不会更改当前配置。" : source === "admin" ? afterRemoval : hasEnvironment ? "保存后优先使用后台密钥，服务器原值保留。" : "输入密钥后可先测试，再保存。"}</span>
                    {provider === "sandbase" && <Link to="/admin/ecommerce/douyin">管理爆款视频采集</Link>}
                </div>
                {feedback && (
                    <div role="status">
                        <Alert showIcon type={feedback.type} title={feedback.text} />
                    </div>
                )}
            </div>
            <AdminModal
                open={Boolean(confirm)}
                title={confirm === "remove" ? `移除 ${title} 后台密钥？` : `测试 ${title} 连接？`}
                okText={confirm === "remove" ? "确认移除" : "发起测试"}
                cancelText="取消"
                okButtonProps={{ danger: confirm === "remove" }}
                confirmLoading={Boolean(busy)}
                cancelButtonProps={{ disabled: Boolean(busy) }}
                closable={!busy}
                keyboard={!busy}
                mask={{ closable: false }}
                onCancel={() => setConfirm(undefined)}
                onOk={() => {
                    if (confirm) void run(confirm);
                }}
            >
                {confirm === "remove" ? (
                    afterRemoval
                ) : (
                    <>
                        <p>将使用{draft ? sources.draft : sources[source] + "中的密钥"}调用一次第三方接口，可能消耗额度。</p>
                        <p className="mt-2">{test}</p>
                    </>
                )}
            </AdminModal>
        </SettingsSectionCard>
    );
}

export default function EcommerceServicesPage() {
    const client = useQueryClient();
    const [drafts, setDrafts] = useState<Partial<Record<EcommerceProvider, string>>>({});
    const dirty = Object.values(drafts).some(Boolean);
    const blocker = useBlocker(dirty);
    useBeforeUnload((event) => {
        if (dirty) event.preventDefault();
    });
    const query = useQuery({ queryKey: ["admin-ecommerce-services"], queryFn: ({ signal }) => getEcommerceServices(signal), retry: false, refetchOnWindowFocus: false });
    async function refresh() {
        void client.invalidateQueries({ queryKey: ["admin-douyin"] });
        const result = await query.refetch();
        return result.isSuccess ? result.data : undefined;
    }
    return (
        <AdminPageFrame
            title="电商服务密钥"
            description="后台密钥加密保存，不回显原值。测试每次调用一次第三方接口，可能消耗额度。"
            scroll
            actions={
                <Button icon={<RefreshCw className="size-4" aria-hidden="true" />} loading={query.isFetching} onClick={() => void refresh()}>
                    刷新状态
                </Button>
            }
        >
            <div className="admin-settings-stack">
                {query.isPending && (
                    <div className="p-6" role="status">
                        <Spin /> 正在读取服务配置
                    </div>
                )}
                {query.isError && <Alert type="error" showIcon title={query.error.message} action={<Button onClick={() => void refresh()}>重试</Button>} />}
                {query.isSuccess &&
                    query.data.map((status) => <ServiceKey key={status.provider} status={status} draft={drafts[status.provider] ?? ""} onChange={(value) => setDrafts((current) => ({ ...current, [status.provider]: value }))} refresh={refresh} />)}
            </div>
            <AdminModal open={blocker.state === "blocked"} title="放弃未保存的密钥？" okText="放弃并离开" cancelText="继续编辑" okButtonProps={{ danger: true }} onOk={() => blocker.proceed?.()} onCancel={() => blocker.reset?.()}>
                离开将清空本页输入的密钥，已保存的配置保持不变。
            </AdminModal>
        </AdminPageFrame>
    );
}
