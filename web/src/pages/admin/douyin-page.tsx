import { useState } from "react";
import { Link } from "react-router";
import { Alert, Button, Select, Switch, Table, Tag, Spin, App } from "antd";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { boards, hotApi, type BoardStatus } from "@/services/api/douyin";
import { AdminPageFrame } from "./components/admin-shell";
function Controls({ status }: { status: BoardStatus }) {
    const { message } = App.useApp(),
        client = useQueryClient();
    const [board, setBoard] = useState(status.config.Board),
        [pages, setPages] = useState(status.config.MaxPages),
        [hours, setHours] = useState(status.config.IntervalHours || 24),
        [auto, setAuto] = useState(status.config.Auto);
    const dirty = board !== status.config.Board || pages !== status.config.MaxPages || auto !== status.config.Auto || hours !== status.config.IntervalHours;
    const action = useMutation({
        mutationFn: async (sync: boolean | "classify") => {
            if (sync === "classify") {
                const r = await hotApi.classify(board);
                return "已检查 " + r.checked + " 条标题，有明确依据 " + r.classified + " 条";
            }
            if (!sync) {
                await hotApi.save({ Board: board, MaxPages: pages, Auto: auto, IntervalHours: hours });
                return "采集设置已保存";
            }
            const result = await hotApi.sync();
            return boards[result.board] + "已更新 " + result.count + " 条，调用 " + result.calls + " 次";
        },
        retry: false,
        onSuccess: (text) => {
            void message.success(text);
            void client.invalidateQueries({ queryKey: ["douyin"] });
            void client.invalidateQueries({ queryKey: ["douyin-detail"] });
        },
        onSettled: () => client.invalidateQueries({ queryKey: ["admin-douyin"] }),
    });
    const { stats } = status;
    return (
        <div className="grid gap-5 p-4">
            <div className="flex flex-wrap items-center gap-3">
                <Tag color={status.configured ? "green" : "orange"}>{status.keyUnreadable ? "SandBase 密钥无法解密" : status.configured ? "SandBase 密钥已配置" : "未配置 SandBase 密钥"}</Tag>
                <Link to="/admin/ecommerce/services">{status.configured ? "管理密钥" : "配置密钥"}</Link>
                最近尝试 {stats.Recent[0] ? new Date(stats.Recent[0].CreatedAt).toLocaleString() : "暂无"}
            </div>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
                {Object.entries({ "API 调用": stats.Calls, 成功页数: stats.Succeeded, 失败页数: stats.Failed, 累计写入: stats.Videos, 预计美元成本: "$" + status.estimatedUSD.toFixed(3) }).map(([name, val]) => (
                    <div className="rounded-xl border border-current/10 p-4" key={name}>
                        <small>{name}</small>
                        <div className="text-2xl font-semibold tabular-nums">{val}</div>
                    </div>
                ))}
            </div>
            <div className="flex flex-wrap items-center gap-3">
                <Select aria-label="采集榜单" value={board} onChange={setBoard} options={Object.entries(boards).map(([id, name]) => ({ label: name + "榜", value: Number(id) }))} />
                <Select aria-label="每次最大页数" value={pages} onChange={setPages} options={[1, 2, 3].map((value) => ({ value, label: "最多 " + value + " 页" }))} />
                <Switch checked={auto} disabled={action.isPending || (!auto && !status.configured)} onChange={setAuto} aria-label="自动同步" />
                自动同步
                <Select
                    aria-label="同步频率"
                    value={hours}
                    onChange={setHours}
                    options={[
                        { value: 24, label: "每天" },
                        { value: 1, label: "每小时" },
                    ]}
                />
                {auto && (
                    <small>
                        每日最多 {(pages * 24) / hours} 次请求，约 ${((pages * 24) / hours / 1000).toFixed(3)}
                    </small>
                )}
                <Button disabled={!dirty || action.isPending} onClick={() => action.mutate(false)}>
                    保存设置
                </Button>
                <Button type="primary" loading={action.isPending && action.variables === true} disabled={!status.configured || dirty || action.isPending} onClick={() => action.mutate(true)}>
                    手动同步
                </Button>
                <Button disabled={action.isPending} loading={action.isPending && action.variables === "classify"} onClick={() => action.mutate("classify")}>
                    AI 分类 · 最多 25 条
                </Button>
            </div>
            <small>
                AI 分类仅处理所选榜单的未分类标题，使用现有模型，模型费用另计。 作品点赞趋势按需查询，每条缓存 24 小时，计入调用数。榜单每页请求 50 条，每次同步预计最多 ${(pages / 1000).toFixed(3)} 美元。按请求次数估算，免费额度和实际扣费以 SandBase
                账户为准。
                {dirty ? " 请先保存变更。" : status.config.Auto ? " 下次计划 " + new Date(status.config.NextAt * 1000).toLocaleString() : " 自动同步已关闭。"}
            </small>
            {action.error && <Alert type="error" message={action.error.message} />}
            <h3>近期请求</h3>
            <Table
                size="small"
                rowKey="ID"
                dataSource={stats.Recent}
                pagination={false}
                scroll={{ x: 720 }}
                columns={[
                    { title: "采集时间", render: (_, v) => new Date(v.CreatedAt).toLocaleString() },
                    { title: "榜单", render: (_, v) => boards[v.Board] + (v.Page === 0 ? " · 点赞趋势" : "") },
                    { title: "方式", render: (_, v) => (v.Automatic ? "自动" : "手动") },
                    { title: "页码", dataIndex: "Page" },
                    { title: "解析条数", dataIndex: "Count" },
                    { title: "状态", render: (_, v) => ({ started: "发起请求", staged: "未发布", published: "已发布", failed: "失败" })[v.Status] || "未知" },
                    { title: "错误摘要", dataIndex: "Problem" },
                ]}
            />
            <h3>最近错误</h3>
            {stats.Errors.length
                ? stats.Errors.map((v) => (
                      <div key={v.ID}>
                          {new Date(v.CreatedAt).toLocaleString()} · {boards[v.Board]} · 第 {v.Page} 页 · {v.Problem}
                      </div>
                  ))
                : "暂无错误"}
        </div>
    );
}
export default function DouyinPage() {
    const status = useQuery({ queryKey: ["admin-douyin"], queryFn: hotApi.status, retry: false });
    return (
        <AdminPageFrame title="爆款视频采集" description="管理抖音榜单和 SandBase 调用成本" scroll>
            {status.isPending ? <Spin /> : status.isError ? <Alert type="error" message={status.error.message} action={<Button onClick={() => void status.refetch()}>重试</Button>} /> : <Controls status={status.data} />}
        </AdminPageFrame>
    );
}
