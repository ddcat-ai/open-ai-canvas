import { useEffect, useRef, useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Checkbox } from "antd";
import { FileText } from "lucide-react";
import { useNavigate } from "react-router";
import { AppModal } from "@/components/ui/product/app-modal";
import { WorkspaceErrorState, WorkspaceLoadingState } from "@/components/layout/workspace-state";
import { acceptPromotionNotice, getPromotionNotice } from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";

export function PromotionNoticeGate({ children }: { children: ReactNode }) {
    const userId = useUserStore((s) => s.user?.id);
    const cache = useQueryClient();
    const navigate = useNavigate();
    const { message } = App.useApp();
    const [view, setView] = useState(false);
    const [checkedToken, setCheckedToken] = useState<string>();
    const [busy, setBusy] = useState(false);
    const query = useQuery({ queryKey: ["promotion-notice", userId], queryFn: getPromotionNotice, refetchOnMount: "always", refetchOnWindowFocus: "always", refetchInterval: 60_000, retry: false });
    const lifecycle = useRef(0);
    useEffect(() => {
        lifecycle.current++;
        setBusy(false);
        setCheckedToken(undefined);
        return () => {
            lifecycle.current++;
        };
    }, [userId]);
    if (query.isPending || !query.isFetchedAfterMount) return <WorkspaceLoadingState />;
    if (query.isError) return <WorkspaceErrorState onRetry={() => void query.refetch()} />;
    const notice = query.data;
    const required = busy || !notice.acceptedAt;
    async function confirm() {
        if (busy || checkedToken !== notice.token) return;
        const generation = lifecycle.current;
        const active = () => lifecycle.current === generation;
        setBusy(true);
        try {
            await acceptPromotionNotice(notice.token);
            if (!active()) return;
            // A delayed POST may describe an older rule. Only a fresh GET can reopen the gate.
            await cache.cancelQueries({ queryKey: ["promotion-notice", userId], exact: true });
            if (!active()) return;
            await query.refetch({ throwOnError: true });
            if (active()) {
                setCheckedToken(undefined);
                setView(false);
            }
        } catch (e) {
            if (active()) {
                message.error(e instanceof Error ? e.message : "确认失败");
                setCheckedToken(undefined);
            }
        } finally {
            if (active()) setBusy(false);
        }
    }
    return (
        <>
            {!required && (
                <>
                    <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
                        {notice.role === "l2" ? (
                            <span className="text-xs text-muted-foreground">
                                当前有效消费返利比例：<strong className="text-foreground">{notice.effectiveRateBasisPoints / 100}%</strong>（按订单结算时历史规则核算）
                            </span>
                        ) : (
                            <span />
                        )}
                        <button
                            type="button"
                            className="promo-ghost-pill !h-8 !px-3 !text-xs"
                            disabled={query.isFetching}
                            onClick={async () => {
                                const result = await query.refetch();
                                if (!result.isError) setView(true);
                            }}
                        >
                            <FileText className="size-3.5" />
                            <span>收益规则告知书</span>
                        </button>
                    </div>
                    {children}
                </>
            )}
            <AppModal
                title="推广收益规则告知书"
                open={required || view}
                closable={!required}
                keyboard={!required}
                mask={{ closable: !required }}
                width={640}
                onCancel={() => setView(false)}
                footer={
                    required ? (
                        <div className="flex flex-wrap justify-end gap-2">
                            <Button disabled={busy} onClick={() => navigate("/")}>
                                暂不确认，返回首页
                            </Button>
                            <Button type="primary" disabled={checkedToken !== notice.token} loading={busy} onClick={() => void confirm()}>
                                确认并进入
                            </Button>
                        </div>
                    ) : (
                        <Button onClick={() => setView(false)}>关闭</Button>
                    )
                }
            >
                <div className="max-h-[65vh] space-y-4 overflow-y-auto p-2 text-sm leading-6">
                    <p>您的推广收益按实际消费计算，并受以下约定约束。请核对后确认。</p>
                    {notice.role === "l2" ? (
                        <>
                            <dl>
                                <dt>当前有效消费返利比例</dt>
                                <dd className="text-2xl font-semibold">{notice.effectiveRateBasisPoints / 100}%</dd>
                            </dl>
                            <p className="text-muted-foreground">截至 {new Date(notice.asOf).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" })}（北京时间）。待生效的调整尚未计入此比例。</p>
                            <Alert
                                showIcon
                                type="info"
                                title="二级推广收益规则"
                                description="此比例用于当前消费返利计算，不保证每笔实际到账都达到该比例。最终金额以消费结算时生效的规则和核算结果为准，可能低于按比例计算的金额；待核算部分暂不计入，退款会相应扣回。账单中的消费适用有效比例是历史值，与这里的当前设置可能不同。规则变更生效后需重新确认。"
                            />
                            <p>接受邀请仅确认建立推广关系。本次须另行主动确认收益告知书，两次确认相互独立。</p>
                        </>
                    ) : (
                        <>
                            <dl className="grid grid-cols-2 gap-3 border-y border-border py-4">
                                <div>
                                    <dt className="text-muted-foreground">约定返利比例</dt>
                                    <dd className="text-2xl font-semibold">{notice.rateBasisPoints / 100}%</dd>
                                </div>
                                <div>
                                    <dt className="text-muted-foreground">单笔毛利分成上限</dt>
                                    <dd className="text-2xl font-semibold">{notice.capEnabled ? `${notice.profitBasisPoints / 100}%` : "未启用"}</dd>
                                </div>
                            </dl>
                            {notice.capEnabled ? (
                                <>
                                    <Alert
                                        showIcon
                                        type="info"
                                        title="毛利上限优先于约定返利比例"
                                        description={`按实际消费的 ${notice.rateBasisPoints / 100}% 计算返利，但每笔最多计入该笔非负毛利的 ${notice.profitBasisPoints / 100}%。超过上限的部分不计入收益。`}
                                    />
                                    <p>
                                        <strong>最终返利：</strong>取“实际消费金额 × {notice.rateBasisPoints / 100}%”与“非负毛利 × {notice.profitBasisPoints / 100}%”中的较低金额。毛利 = 实际消费金额 −
                                        上游成本；毛利为零或亏损时，返利为零。成本待核实时先列为待核算。
                                    </p>
                                </>
                            ) : (
                                <Alert showIcon type="info" title="当前未启用毛利封顶" description={`当前按实际消费金额的 ${notice.rateBasisPoints / 100}% 计算返利；启用封顶或调整规则后需要重新确认。`} />
                            )}
                        </>
                    )}
                    <p>
                        <strong>税务责任：</strong>收益的纳税义务由收款人自行承担。
                    </p>
                    <p>
                        <strong>实际消费：</strong>仅统计任务完成后的实际扣款，10 积分折合 1 元。充值、冻结及未实际扣款不计入；已结算消费退款会相应调整返利。
                    </p>
                    <p>
                        <strong>账单与结算：</strong>逐笔按适用规则计算后合并展示，按月审核并线下打款。历史账单使用当时的规则，后续调整不重算旧账。
                    </p>
                    {required ? (
                        <div className="px-1 py-2">
                            <Checkbox checked={checkedToken === notice.token} onChange={(e) => setCheckedToken(e.target.checked ? notice.token : undefined)}>
                                我已阅读并知悉上述收益计算规则{notice.role !== "l2" && notice.capEnabled ? "，包括毛利上限优先于约定返利比例" : ""}。
                            </Checkbox>
                        </div>
                    ) : (
                        <p className="text-muted-foreground">确认时间：{new Date(notice.acceptedAt!).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" })}（北京时间）</p>
                    )}
                </div>
            </AppModal>
        </>
    );
}
