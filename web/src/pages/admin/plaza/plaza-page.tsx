import { useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Select, Space, Table, Tabs, Tag } from "antd";
import { useUserStore } from "@/stores/use-user-store";
import { AdminPageFrame } from "../components/admin-shell";
import { draftPlazaCandidate, importPlazaCandidates, listAdminPlazaWorks, listPlazaCandidates, type PlazaCandidate, type PlazaStatus, type PlazaSubmission } from "@/services/api/plaza";
import { parsePlazaCandidateCsv } from "./candidate-csv";
import { CandidateDraftEditor } from "./candidate-draft-editor";
import { plazaStatusLabels, WorkReview } from "./work-review";

export default function AdminPlazaPage() {
    const { message } = App.useApp();
    const client = useQueryClient();
    const userId = useUserStore((state) => state.user?.id);
    const [tab, setTab] = useState("works");
    const [status, setStatus] = useState<PlazaStatus | "all">("pending");
    const [search, setSearch] = useState("");
    const [selection, setSelection] = useState<{ work: PlazaSubmission; edit: boolean }>();
    const [busy, setBusy] = useState("");
    const fileInput = useRef<HTMLInputElement>(null);
    const works = useQuery({
        queryKey: ["admin-plaza", "works", status],
        queryFn: ({ signal }) => listAdminPlazaWorks(status === "all" ? undefined : status, signal),
        enabled: tab === "works",
    });
    const candidates = useQuery({
        queryKey: ["admin-plaza", "candidates"],
        queryFn: ({ signal }) => listPlazaCandidates(signal),
        enabled: tab === "candidates",
    });

    const changed = () => {
        setSelection(undefined);
        void client.invalidateQueries({ queryKey: ["admin-plaza"] });
        void client.invalidateQueries({ queryKey: ["plaza"] });
    };
    const readCsv = async (file: File) => {
        setBusy("import");
        try {
            const items = parsePlazaCandidateCsv(await file.text());
            const result = await importPlazaCandidates(items);
            message.success(`已处理 ${items.length} 条候选，新增 ${result.imported} 条`);
            await client.invalidateQueries({ queryKey: ["admin-plaza", "candidates"] });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "导入候选失败");
        } finally {
            setBusy("");
        }
    };
    const openCandidate = async (candidate: PlazaCandidate) => {
        setBusy(candidate.id);
        try {
            const work = await draftPlazaCandidate(candidate.id);
            setSelection({ work, edit: work.submitterId === userId && (work.status === "draft" || work.status === "returned") });
            await client.invalidateQueries({ queryKey: ["admin-plaza"] });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "打开候选作品失败");
        } finally {
            setBusy("");
        }
    };
    const matches = (row: { title: string; author: string }) => (row.title + " " + row.author).toLocaleLowerCase().includes(search.trim().toLocaleLowerCase());
    const error = tab === "works" ? works.error : candidates.error;
    return (
        <AdminPageFrame title="灵感广场" description="审核作品、管理已上架内容，并从本地采集的候选中选片。" scroll>
            <Tabs activeKey={tab} onChange={(key) => { setTab(key); setSearch(""); }} items={[
                { key: "works", label: "作品审核与上架" }, { key: "candidates", label: "外部候选库" },
            ]} />
            <Space wrap style={{ marginBottom: 12 }}>
                {tab === "works" && <Select aria-label="作品状态" value={status} onChange={setStatus} style={{ width: 132 }}
                    options={[{ value: "all", label: "全部状态" }, ...Object.entries(plazaStatusLabels).map(([value, label]) => ({ value, label }))]} />}
                <Input.Search aria-label="搜索作品或作者" placeholder="搜索作品或作者" allowClear value={search} onChange={(e) => setSearch(e.target.value)} />
                {tab === "candidates" && <>
                    <Button onClick={() => fileInput.current?.click()} loading={busy === "import"} disabled={Boolean(busy)}>导入本机 CSV</Button>
                    <input ref={fileInput} type="file" accept=".csv,text/csv" hidden onChange={(e) => {
                        const file = e.currentTarget.files?.[0]; e.currentTarget.value = ""; if (file) void readCsv(file);
                    }} />
                </>}
            </Space>
            {error && <Alert type="error" showIcon title={error.message} action={<Button size="small" onClick={() => void (tab === "works" ? works : candidates).refetch()}>重试</Button>} />}
            {tab === "works" ? (
                <Table<PlazaSubmission> rowKey="id" size="small" scroll={{ x: 790 }} loading={works.isLoading} dataSource={works.data?.filter(matches)} pagination={{ pageSize: 20 }}
                    locale={{ emptyText: works.error ? "读取失败" : "暂无符合条件的作品" }} columns={[
                        { title: "作品", dataIndex: "title", render: (title: string, row) => <Button type="link" onClick={() => setSelection({ work: row, edit: false })}>{title}</Button> },
                        { title: "原作者", dataIndex: "author" }, { title: "分类", dataIndex: "category" },
                        { title: "来源", dataIndex: "sourcePlatform" },
                        { title: "状态", render: (_, row) => <Space><Tag>{plazaStatusLabels[row.status]}</Tag>{row.featured && <Tag color="gold">精选</Tag>}</Space> },
                        { title: "同款", render: (_, row) => row.remixEnabled ? "已开放" : row.remixRequested && row.status === "pending" ? "申请复用" : "—" },
                        { title: "操作", render: (_, row) => {
                            const edit = Boolean(row.candidateId && row.submitterId === userId && (row.status === "draft" || row.status === "returned"));
                            return <Button onClick={() => setSelection({ work: row, edit })}>{edit ? "编辑送审" : row.status === "pending" ? "审核作品" : "查看管理"}</Button>;
                        } },
                    ]} />
            ) : (
                <Table<PlazaCandidate> rowKey="id" size="small" scroll={{ x: 770 }} loading={candidates.isLoading} dataSource={candidates.data?.filter(matches)} pagination={{ pageSize: 20 }}
                    locale={{ emptyText: candidates.error ? "读取失败" : "暂无候选作品" }} columns={[
                        { title: "候选作品", dataIndex: "title" }, { title: "原作者", dataIndex: "author" },
                        { title: "原作", render: (_, row) => <a href={row.sourceUrl} target="_blank" rel="noreferrer">在 LibTV 查看</a> },
                        { title: "收录状态", render: (_, row) => row.workId ? "已转为作品" : "待选片" },
                        { title: "操作", render: (_, row) => <Button disabled={Boolean(busy)} loading={busy === row.id} onClick={() => void openCandidate(row)}>{row.workId ? "查看关联作品" : "转为草稿"}</Button> },
                    ]} />
            )}
            {selection?.edit && <CandidateDraftEditor key={selection.work.id} work={selection.work} onClose={() => setSelection(undefined)} onSubmitted={() => { changed(); setTab("works"); setSearch(""); setStatus("pending"); }} />}
            {selection && !selection.edit && <WorkReview key={selection.work.id} work={selection.work} onClose={() => setSelection(undefined)} onReviewed={changed} />}
        </AdminPageFrame>
    );
}
