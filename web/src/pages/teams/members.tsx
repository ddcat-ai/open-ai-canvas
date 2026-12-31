import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Popconfirm, Select, Table, Tag } from "antd";
import { UserPlus } from "lucide-react";
import { Link, useNavigate, useOutletContext } from "react-router";
import { PageHeader, TableSurface, WorkspacePage } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal";
import { teamCredits, teamKeys } from "@/lib/team-query-keys";
import { disbandTeam, inviteTeamUser, leaveTeam, listTeamInvitations, listTeamMembers, removeTeamMember, revokeTeamInvitation, searchTeamInviteCandidates, transferTeamOwnership, type TeamSummary } from "@/services/api/teams";
import { useUserStore } from "@/stores/use-user-store";
import "./teams.css";

const invitationLabels = { pending: "等待接受", accepted: "已接受", rejected: "已拒绝", revoked: "已撤回", expired: "已过期" };

export function TeamMembersPane() {
    const team = useOutletContext<TeamSummary>();
    const userId = useUserStore((state) => state.user?.id) || "";
    const owner = team.role === "owner";
    const isGroup = Boolean(team.parentId);
    const queryClient = useQueryClient();
    const navigate = useNavigate();
    const { message } = App.useApp();
    const [open, setOpen] = useState(false);
    const [search, setSearch] = useState("");
    const [query, setQuery] = useState("");
    const [transferOpen, setTransferOpen] = useState(false);
    const [transferTarget, setTransferTarget] = useState<string>();
    const [leaveGuideOpen, setLeaveGuideOpen] = useState(false);
    const [disbandOpen, setDisbandOpen] = useState(false);
    const [confirmName, setConfirmName] = useState("");
    useEffect(() => {
        const timer = setTimeout(() => setQuery(search.trim()), 250);
        return () => clearTimeout(timer);
    }, [search]);
    const prefix = teamKeys.space(userId, team.id);
    const members = useQuery({ queryKey: [...prefix, "members"], queryFn: ({ signal }) => listTeamMembers(team.id, signal) });
    const invitations = useQuery({ queryKey: [...prefix, "invitations"], queryFn: ({ signal }) => listTeamInvitations(team.id, signal), enabled: owner });
    const candidates = useQuery({ queryKey: [...prefix, "candidates", query], queryFn: ({ signal }) => searchTeamInviteCandidates(team.id, query, signal), enabled: owner && open && Boolean(query) });
    const transferableMembers = members.data?.filter((member) => member.role === "member") || [];
    const action = useMutation({
        mutationFn: async (input: { kind: "invite" | "revoke" | "remove" | "leave"; id?: string }) => {
            if (input.kind === "invite") return inviteTeamUser(team.id, input.id!);
            if (input.kind === "revoke") return revokeTeamInvitation(team.id, input.id!);
            if (input.kind === "remove") return removeTeamMember(team.id, input.id!);
            return leaveTeam(team.id);
        },
        onSuccess: async (_, input) => {
            if (input.kind === "leave") {
                queryClient.removeQueries({ queryKey: prefix });
                navigate("/teams");
            }
            await queryClient.invalidateQueries({ queryKey: teamKeys.all(userId) });
            message.success(input.kind === "invite" ? "邀请已发送" : "操作成功");
        },
        onError: (error) => message.error(error.message),
    });
    const transfer = useMutation({
        mutationFn: async () => {
            if (!transferTarget) throw new Error("请选择新的所有者");
            return transferTeamOwnership(team.id, transferTarget);
        },
        onSuccess: async () => {
            setTransferOpen(false);
            setTransferTarget(undefined);
            await queryClient.invalidateQueries({ queryKey: teamKeys.all(userId) });
            message.success("所有权已转让，你现在是普通成员，可随时退出团队");
        },
        onError: (error) => message.error(error.message),
    });
    const disband = useMutation({
        mutationFn: () => disbandTeam(team.id),
        onSuccess: async (result) => {
            setDisbandOpen(false);
            setConfirmName("");
            navigate(team.parentId ? `/teams/${encodeURIComponent(team.parentId)}` : "/teams", { replace: true });
            for (const id of result.disbandedTeamIds) {
                void queryClient.cancelQueries({ queryKey: teamKeys.space(userId, id) });
                queryClient.removeQueries({ queryKey: teamKeys.space(userId, id) });
            }
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: teamKeys.list(userId) }),
                queryClient.invalidateQueries({ queryKey: teamKeys.credits(userId) }),
                queryClient.invalidateQueries({ queryKey: teamKeys.invitations(userId) }),
                ...(team.parentId ? [queryClient.invalidateQueries({ queryKey: teamKeys.space(userId, team.parentId) })] : []),
            ]);
            if (!isGroup || result.refundedMicrocredits > 0) {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
            }
            message.success(result.refundedMicrocredits > 0 ? `已解散，退回 ${teamCredits(result.refundedMicrocredits)} 积分` : isGroup ? "小组已解散" : "空间已解散");
        },
        onError: (error) => message.error(error.message),
    });
    const openTransfer = () => {
        setLeaveGuideOpen(false);
        setTransferTarget(transferableMembers[0]?.id);
        setTransferOpen(true);
    };
    const openDisband = () => {
        setLeaveGuideOpen(false);
        setConfirmName("");
        setDisbandOpen(true);
    };
    const busy = action.isPending || transfer.isPending || disband.isPending;
    const content = (
        <div className="team-pane space-y-5">
            <div className="studio-band team-pane-band">
                <PageHeader
                    title="成员与邀请"
                    description="成员共享团队内容，个人账号与个人积分保持独立。"
                    actions={
                        owner ? (
                            <Button type="primary" icon={<UserPlus className="size-4" />} onClick={() => setOpen(true)}>
                                邀请成员
                            </Button>
                        ) : (
                            <Popconfirm title="退出当前空间？" description={team.parentId ? "小组会收回你的可用额度，你仍是公司成员。" : "同时退出该公司下的所有小组，各空间分别收回你的可用额度。"} onConfirm={() => action.mutateAsync({ kind: "leave" })}>
                                <Button danger loading={action.isPending}>
                                    退出团队
                                </Button>
                            </Popconfirm>
                        )
                    }
                />
            </div>
            {members.isError ? <Alert type="error" title="成员读取失败" description={members.error.message} action={<Button onClick={() => void members.refetch()}>重试</Button>} /> : null}
            <TableSurface>
                <Table
                    rowKey="id"
                    loading={members.isPending}
                    dataSource={members.data}
                    pagination={false}
                    scroll={{ x: 550 }}
                    columns={[
                        {
                            title: "成员",
                            key: "name",
                            render: (_, member) => (
                                <div>
                                    <strong>{member.displayName || member.username}</strong>
                                    <div className="text-xs text-foreground/60">@{member.username}</div>
                                </div>
                            ),
                        },
                        { title: "角色", dataIndex: "role", render: (role) => <Tag>{role === "owner" ? "所有者" : "成员"}</Tag> },
                        {
                            title: "操作",
                            key: "actions",
                            render: (_, member) =>
                                owner && member.role !== "owner" ? (
                                    <Popconfirm
                                        title={`移除 ${member.displayName || member.username}？`}
                                        description={team.parentId ? "可用额度退回小组，已有小组素材保留。" : "同时移出该公司下的所有小组，每个空间分别回收该成员的可用额度。"}
                                        onConfirm={() => action.mutateAsync({ kind: "remove", id: member.id })}
                                    >
                                        <Button danger size="small" disabled={busy}>
                                            移除
                                        </Button>
                                    </Popconfirm>
                                ) : (
                                    <span className="text-foreground/40">—</span>
                                ),
                        },
                    ]}
                />
            </TableSurface>
            {owner ? (
                <>
                    <section className="space-y-3">
                        <h2 className="font-semibold">邀请记录</h2>
                        {invitations.isError ? <Alert type="error" title={invitations.error.message} /> : null}
                        <TableSurface>
                            <Table
                                rowKey="id"
                                loading={invitations.isPending}
                                dataSource={invitations.data}
                                pagination={{ pageSize: 10 }}
                                scroll={{ x: 550 }}
                                columns={[
                                    { title: "被邀请人", dataIndex: "inviteeName" },
                                    { title: "状态", dataIndex: "status", render: (status: keyof typeof invitationLabels) => <Tag>{invitationLabels[status]}</Tag> },
                                    { title: "有效期", dataIndex: "expiresAt", render: (value: string) => new Date(value).toLocaleString() },
                                    {
                                        title: "操作",
                                        key: "actions",
                                        render: (_, invitation) =>
                                            invitation.status === "pending" ? (
                                                <Button size="small" disabled={busy} onClick={() => action.mutate({ kind: "revoke", id: invitation.id })}>
                                                    撤回
                                                </Button>
                                            ) : null,
                                    },
                                ]}
                            />
                        </TableSurface>
                    </section>
                    <section className="space-y-3" aria-label="空间管理">
                        <h2 className="font-semibold">空间管理</h2>
                        <div className="team-management-card">
                            <div className="team-management-row">
                                <div className="team-management-copy">
                                    <h3>转让所有权</h3>
                                    {isGroup ? (
                                        <p>小组由所属公司「{team.parentName || "所属公司"}」统一管理，请在所属公司转让所有权。</p>
                                    ) : (
                                        <>
                                            <p>将当前空间及全部下属小组的所有权转让给一名活跃普通成员，转让后你将降为普通成员。</p>
                                            {!members.isPending && transferableMembers.length === 0 ? <p className="team-management-hint">当前没有其他可转让的活跃成员，请先邀请成员加入。</p> : null}
                                        </>
                                    )}
                                </div>
                                {isGroup ? (
                                    <Link to={`/teams/${encodeURIComponent(team.parentId!)}/members`}>
                                        <Button>前往所属公司</Button>
                                    </Link>
                                ) : (
                                    <Button disabled={busy || transferableMembers.length === 0} onClick={openTransfer}>
                                        转让所有权
                                    </Button>
                                )}
                            </div>
                            <div className="team-management-row">
                                <div className="team-management-copy">
                                    <h3>退出团队</h3>
                                    <p>{isGroup ? "所有者不能直接退出小组，请先在所属公司转让所有权，或直接解散该小组。" : "所有者不能直接退出空间，请先转让所有权后再退出，或直接解散空间。"}</p>
                                </div>
                                <Button disabled={busy} onClick={() => setLeaveGuideOpen(true)}>
                                    退出团队
                                </Button>
                            </div>
                            <div className="team-management-row">
                                <div className="team-management-copy">
                                    <h3>{isGroup ? "解散小组" : "解散空间"}</h3>
                                    <p>
                                        {isGroup
                                            ? "撤销所有成员访问并撤回待处理邀请，可用积分退回所属公司公共池。画布、素材与资金流水保留供审计。"
                                            : "一并解散全部下属小组，撤销所有成员访问并撤回待处理邀请，可用积分逐级退回个人钱包。画布、素材与资金流水保留供审计。"}
                                    </p>
                                </div>
                                <Button danger disabled={busy} onClick={openDisband}>
                                    {isGroup ? "解散小组" : "解散空间"}
                                </Button>
                            </div>
                        </div>
                    </section>
                </>
            ) : null}
            <AppModal centered title={team.parentId ? "邀请公司成员加入小组" : "邀请平台用户"} open={open} onCancel={() => setOpen(false)} footer={null}>
                <div className="space-y-4">
                    <Input.Search value={search} onChange={(event) => setSearch(event.target.value)} placeholder="输入账号或名称" aria-label="查找平台用户" />
                    <p className="text-xs text-foreground/60">{team.parentId ? `可邀请已加入「${team.parentName}」的成员。` : "对方接受后才会加入团队。"}同名用户请核对账号。</p>
                    {candidates.isError ? <Alert type="error" title={candidates.error.message} /> : null}
                    {query && candidates.isFetching ? <p role="status">正在搜索…</p> : null}
                    {query && candidates.data?.length === 0 ? <p>未找到可匹配的用户</p> : null}
                    {candidates.data?.map((candidate) => (
                        <div key={candidate.id} className="flex items-center justify-between gap-3 rounded-lg bg-muted p-3">
                            <div className="min-w-0 wrap-anywhere">
                                <strong>{candidate.displayName || candidate.username}</strong>
                                <p className="text-xs text-foreground/60">@{candidate.username}</p>
                            </div>
                            <Button className="shrink-0" size="small" disabled={candidate.status !== "available" || busy} onClick={() => action.mutate({ kind: "invite", id: candidate.id })}>
                                {candidate.status === "member" ? "已加入" : candidate.status === "pending" ? "待接受" : "邀请"}
                            </Button>
                        </div>
                    ))}
                </div>
            </AppModal>
            <AppModal
                centered
                title="转让所有权"
                open={transferOpen}
                onCancel={() => {
                    if (!transfer.isPending) setTransferOpen(false);
                }}
                onOk={() => transfer.mutate()}
                okText="确认转让"
                confirmLoading={transfer.isPending}
                okButtonProps={{ disabled: !transferTarget }}
            >
                <div className="space-y-4">
                    <Alert type="warning" showIcon title="转让后权限将立即切换" description="该空间及其全部下属小组的所有权将一并移交给新所有者（若对方不在某小组内将自动加入并开账）。你将降为普通成员，之后可随时退出团队。" />
                    <label className="block space-y-2">
                        <span>新所有者</span>
                        <Select
                            aria-label="选择新所有者"
                            className="w-full"
                            value={transferTarget}
                            disabled={transfer.isPending}
                            placeholder="请选择活跃普通成员"
                            options={transferableMembers.map((member) => ({
                                value: member.id,
                                label: `${member.displayName || member.username} (@${member.username})`,
                            }))}
                            onChange={(value) => setTransferTarget(value)}
                        />
                    </label>
                </div>
            </AppModal>
            <AppModal
                centered
                title="所有者不能直接退出"
                open={leaveGuideOpen}
                onCancel={() => setLeaveGuideOpen(false)}
                footer={
                    <div className="flex justify-end gap-2">
                        <Button onClick={() => setLeaveGuideOpen(false)}>取消</Button>
                        {isGroup ? (
                            <Link to={`/teams/${encodeURIComponent(team.parentId!)}/members`} onClick={() => setLeaveGuideOpen(false)}>
                                <Button>前往所属公司转让</Button>
                            </Link>
                        ) : (
                            <Button disabled={transferableMembers.length === 0} onClick={openTransfer}>
                                转让所有权
                            </Button>
                        )}
                        <Button danger onClick={openDisband}>
                            {isGroup ? "解散小组" : "解散空间"}
                        </Button>
                    </div>
                }
            >
                <p className="text-sm text-foreground/75">
                    {isGroup
                        ? `你仍是「${team.name}」的所有者。如需退出，请先在所属公司「${team.parentName || "所属公司"}」中将所有权转让给其他成员，或直接解散当前小组。`
                        : `你仍是「${team.name}」的所有者。如需退出，请先将所有权转让给其他活跃成员，随后即可作为普通成员退出；若不再需要该空间，也可以直接解散。`}
                </p>
            </AppModal>
            <AppModal
                centered
                title={isGroup ? "解散小组" : "解散空间"}
                open={disbandOpen}
                onCancel={() => {
                    if (!disband.isPending) setDisbandOpen(false);
                }}
                onOk={() => disband.mutate()}
                okText={isGroup ? "确认解散小组" : "确认解散空间"}
                confirmLoading={disband.isPending}
                okButtonProps={{ danger: true, disabled: confirmName.trim() !== team.name }}
            >
                <div className="space-y-4">
                    <Alert
                        type="error"
                        showIcon
                        title="解散后所有成员将立即失去访问权限"
                        description={
                            isGroup
                                ? "系统将撤回待处理邀请并回收全部可用积分至所属公司公共池；存在进行中任务、未结清订单或冻结积分时将无法解散。画布、素材与资金流水仍保留在数据库中供审计。"
                                : "系统将级联解散全部下属小组、撤回待处理邀请，并将全部可用积分逐级退回你的个人钱包；存在进行中任务、未结清订单或冻结积分时将无法解散。画布、素材与资金流水仍保留在数据库中供审计。"
                        }
                    />
                    <label className="block space-y-2">
                        <span>
                            请输入空间名称 <strong>{team.name}</strong> 以确认解散
                        </span>
                        <Input
                            aria-label="确认空间名称"
                            value={confirmName}
                            disabled={disband.isPending}
                            placeholder={team.name}
                            onChange={(event) => setConfirmName(event.target.value)}
                            onPressEnter={() => {
                                if (confirmName.trim() === team.name && !disband.isPending) disband.mutate();
                            }}
                        />
                    </label>
                </div>
            </AppModal>
        </div>
    );
    return <WorkspacePage className="studio-collection-page">{content}</WorkspacePage>;
}
