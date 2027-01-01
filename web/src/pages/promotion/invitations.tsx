import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Checkbox, Input, InputNumber, Table } from "antd";
import { AppModal } from "@/components/ui/product/app-modal";
import { getPromotionInvitations, invitePromotionPartner, respondPromotionInvitation, type PromotionInvitation } from "@/services/api/promotion-invitations";
import type { PromotionAccess } from "@/services/api/promotion";
import { beijingTime } from "./customers";
import { PromotionDownlineParametersPanel } from "./downline-parameters";

const statuses = { pending: "待接受", accepted: "已接受", rejected: "已拒绝", revoked: "已撤回" };
export function PromotionInvitationsPanel({ userId, access }: { userId: string; access?: PromotionAccess }) {
    const sent = access?.role === "l1";
    const { message } = App.useApp();
    const client = useQueryClient();
    const query = useQuery({ queryKey: ["promotion-invitations", userId, sent], queryFn: () => getPromotionInvitations(sent), retry: false });
    const [creating, setCreating] = useState(false);
    const [account, setAccount] = useState("");
    const [rate, setRate] = useState<number | null>(null);
    const [cap, setCap] = useState<number | null>(null);
    const [accepting, setAccepting] = useState<PromotionInvitation>();
    const [agreed, setAgreed] = useState(false);
    const [busy, setBusy] = useState(false);
    async function refresh() {
        await query.refetch();
        await client.invalidateQueries({ queryKey: ["promotion-notice", userId] });
        await client.invalidateQueries({ queryKey: ["promotion-access", userId] });
    }
    async function respond(row: PromotionInvitation, action: "accept" | "reject" | "revoke") {
        if (busy || (action === "accept" && !agreed)) return;
        setBusy(true);
        try {
            await respondPromotionInvitation(row.id, action, action === "accept" && agreed);
            setAccepting(undefined);
            setAgreed(false);
            message.success(action === "accept" ? "已接受邀请，请继续阅读并确认推广收益规则告知书" : action === "reject" ? "已拒绝邀请" : "已撤回邀请");
            await refresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败，请刷新后重试");
        } finally {
            setBusy(false);
        }
    }
    async function create() {
        if (busy || !account.trim() || rate === null || cap === null) return;
        setBusy(true);
        try {
            await invitePromotionPartner({ account: account.trim(), rateBasisPoints: Math.round(rate * 100), capBasisPoints: Math.round(cap * 100) });
            setCreating(false);
            setAccount("");
            setRate(null);
            setCap(null);
            message.success("邀请已发送，等待对方接受");
            await refresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "邀请失败");
        } finally {
            setBusy(false);
        }
    }
    return (
        <section className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="promo-note-bar flex-1">
                    <span>
                        <strong className="font-medium text-foreground">{sent ? "我的二级代理与邀请" : "待处理的二级推广邀请"}：</strong>
                        接受后成为邀请方的二级合作级推广者，并须阅读确认收益规则告知书；平台不处理税务，纳税义务由收款人自行承担。
                    </span>
                </div>
                <div className="flex items-center gap-2">
                    {sent && (
                        <Button type="primary" size="small" onClick={() => setCreating(true)}>
                            邀请二级代理
                        </Button>
                    )}
                    <Button size="small" loading={query.isFetching} onClick={() => void refresh()}>
                        刷新邀请
                    </Button>
                </div>
            </div>
            {sent && <PromotionDownlineParametersPanel userId={userId} />}
            {sent && <p className="text-xs text-muted-foreground">当前可接收客户的二级代理：{access.downlines.map((row) => row.label).join("、") || "暂无"}</p>}
            {query.error && <Alert type="error" showIcon title={query.error.message} />}
            <Table<PromotionInvitation>
                rowKey="id"
                dataSource={query.error ? [] : query.data?.items || []}
                loading={query.isFetching}
                scroll={{ x: 600 }}
                locale={{ emptyText: "暂无邀请" }}
                columns={[
                    { title: "邀请编号", dataIndex: "id" },
                    { title: "发送时间（北京时间）", render: (_, row) => beijingTime(row.createdAt) },
                    { title: "状态", render: (_, row) => statuses[row.status] },
                    {
                        title: "操作",
                        render: (_, row) =>
                            row.status === "pending" ? (
                                sent ? (
                                    <Button disabled={busy} onClick={() => void respond(row, "revoke")}>
                                        撤回邀请
                                    </Button>
                                ) : (
                                    <div className="flex gap-2">
                                        <Button
                                            type="primary"
                                            disabled={busy}
                                            onClick={() => {
                                                setAccepting(row);
                                                setAgreed(false);
                                            }}
                                        >
                                            接受邀请
                                        </Button>
                                        <Button disabled={busy} onClick={() => void respond(row, "reject")}>
                                            拒绝邀请
                                        </Button>
                                    </div>
                                )
                            ) : (
                                "—"
                            ),
                    },
                ]}
            />
            <AppModal title="邀请二级代理" open={creating} onCancel={() => !busy && setCreating(false)} onOk={() => void create()} okText="发送邀请" confirmLoading={busy} okButtonProps={{ disabled: !account.trim() || rate === null || cap === null }}>
                <div className="space-y-4">
                    <Input aria-label="对方账号" placeholder="对方已注册的用户名或邮箱" maxLength={120} value={account} disabled={busy} onChange={(event) => setAccount(event.target.value)} />
                    <label className="block">
                        分给下级的消费返利比例
                        <InputNumber aria-label="分给下级的消费返利比例" min={0} max={100} precision={2} addonAfter="%" value={rate} disabled={busy} onChange={setRate} />
                    </label>
                    <label className="block">
                        下级毛利分成封顶比例
                        <InputNumber aria-label="下级毛利分成封顶比例" min={0} max={100} precision={2} addonAfter="%" value={cap} disabled={busy} onChange={setCap} />
                    </label>
                    <p>消费返利比例不得高于自己的比例；下级封顶比例不得高于全局毛利封顶比例，以服务端校验为准。首次参数在接受时生效，后续修改须审批。邀请编号用于核对，不展示对方账户资料。</p>
                </div>
            </AppModal>
            <AppModal
                title="接受二级推广邀请"
                open={Boolean(accepting)}
                onCancel={() => !busy && setAccepting(undefined)}
                onOk={() => accepting && void respond(accepting, "accept")}
                okText="确认接受邀请"
                confirmLoading={busy}
                okButtonProps={{ disabled: !agreed }}
            >
                <div className="space-y-4">
                    <p>邀请编号：{accepting?.id}。请先与邀请方核对。接受后将建立上下级推广关系，不能再作为被推广客户。此次操作不代替收益规则告知书确认。</p>
                    <p>平台不处理税务，纳税义务由收款人自行承担。</p>
                    <Checkbox checked={agreed} disabled={busy} onChange={(event) => setAgreed(event.target.checked)}>
                        我已核对邀请并同意建立二级推广关系
                    </Checkbox>
                </div>
            </AppModal>
        </section>
    );
}
