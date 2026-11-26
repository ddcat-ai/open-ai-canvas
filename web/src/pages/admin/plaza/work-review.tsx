import { App, Button, Checkbox, Descriptions, Input, Modal, Space, Tag, Typography } from "antd";
import { useState } from "react";
import { adminResourceFileUrl } from "@/services/api/admin-storage";
import { previewPlazaSubmissionCanvas, reviewPlazaWork, type PlazaReviewAction, type PlazaStatus, type PlazaSubmission } from "@/services/api/plaza";

export const plazaStatusLabels: Record<PlazaStatus, string> = {
    draft: "草稿", pending: "待审核", returned: "已退回", rejected: "已拒绝", published: "已上架", unpublished: "已下架",
};

const reviewLabels: Record<PlazaReviewAction, string> = {
    approve: "通过并上架", return: "退回补充", reject: "拒绝", feature: "设为精选", unfeature: "取消精选",
    unpublish: "下架作品", disableRemix: "停止新同款",
};

export function WorkReview({ work, onClose, onReviewed }: { work: PlazaSubmission; onClose: () => void; onReviewed: () => void }) {
    const { message } = App.useApp();
    const [note, setNote] = useState("");
    const [allowRemix, setAllowRemix] = useState(false);
    const [copyHref, setCopyHref] = useState("");
    const [creating, setCreating] = useState(false);
    const [action, setAction] = useState<PlazaReviewAction>();
    const [saving, setSaving] = useState(false);
    const pending = work.status === "pending";
    const published = work.status === "published";
    const mediaUrl = work.mediaResourceId ? adminResourceFileUrl(work.mediaResourceId) : work.mediaUrl;
    const coverUrl = work.coverResourceId ? adminResourceFileUrl(work.coverResourceId) : work.coverUrl;
    const reasonRequired = action === "return" || action === "reject";

    const preview = async () => {
        setCreating(true);
        try {
            const copy = await previewPlazaSubmissionCanvas(work.id);
            const params = new URLSearchParams();
            if (copy.focusNodeId) params.set("focusNode", copy.focusNodeId);
            setCopyHref(`/canvas/${encodeURIComponent(copy.projectId)}${params.size ? `?${params}` : ""}`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "试开副本失败");
        } finally {
            setCreating(false);
        }
    };

    const review = async () => {
        if (!action || (reasonRequired && !note.trim())) return;
        setSaving(true);
        try {
            await reviewPlazaWork(work.id, { action, note: note.trim(), ...(action === "approve" ? { allowRemix } : {}) });
            message.success(action === "approve" ? "作品已发布到灵感广场" : `已完成：${reviewLabels[action]}`);
            onReviewed();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setSaving(false);
        }
    };

    const choose = (next: PlazaReviewAction) => { setNote(""); setAction(next); };
    return (
        <Modal open title={work.title} width={800} onCancel={onClose} footer={null}>
            <Space direction="vertical" size="middle" style={{ width: "100%" }}>
                {work.mediaType === "video" ? (
                    <video controls src={mediaUrl} poster={coverUrl} preload="metadata" style={{ width: "100%", maxHeight: 300, background: "#171717" }} />
                ) : <img src={mediaUrl} alt={work.title} style={{ maxWidth: "100%", maxHeight: 300, objectFit: "contain" }} />}
                <Descriptions bordered size="small" column={2}>
                    <Descriptions.Item label="状态">{plazaStatusLabels[work.status]} {work.featured && <Tag color="gold">精选</Tag>}</Descriptions.Item>
                    <Descriptions.Item label="投稿渠道">{work.candidateId ? "外部收录" : "站内画布"}</Descriptions.Item>
                    <Descriptions.Item label="原作者">{work.author}</Descriptions.Item>
                    <Descriptions.Item label="来源平台">{work.sourcePlatform}</Descriptions.Item>
                    {Boolean(work.originalCredits?.length) && <Descriptions.Item label="继承的作品署名" span={2}>
                        <ul>{work.originalCredits?.map((credit, index) => <li key={index}>
                            {credit.author} · {credit.sourcePlatform} {credit.sourceUrl && <a href={credit.sourceUrl} target="_blank" rel="noreferrer">查看原作</a>}
                        </li>)}</ul>
                    </Descriptions.Item>}
                    <Descriptions.Item label="原作">{work.sourceUrl ? <a href={work.sourceUrl} target="_blank" rel="noreferrer">打开原作</a> : "站内作品"}</Descriptions.Item>
                    <Descriptions.Item label="封面">{coverUrl ? <a href={coverUrl} target="_blank" rel="noreferrer">查看原尺寸封面</a> : "未提供"}</Descriptions.Item>
                    <Descriptions.Item label="分类">{work.category}</Descriptions.Item>
                    <Descriptions.Item label="公开展示许可">{work.displayConsent ? "投稿人已确认" : "待确认"}</Descriptions.Item>
                    <Descriptions.Item label="作品简介" span={2}>{work.description || "—"}</Descriptions.Item>
                    <Descriptions.Item label="授权依据与范围" span={2}><span style={{ whiteSpace: "pre-wrap" }}>{work.rightsNote || "待补充"}</span></Descriptions.Item>
                    <Descriptions.Item label="画布复用" span={2}>{published ? (work.remixEnabled ? "已开放一键同款" : "仅供展示") : work.remixRequested ? "申请开放一键同款" : "仅申请展示"}</Descriptions.Item>
                    {work.remixRequested && <Descriptions.Item label="随副本复制素材" span={2}>投稿人选定了 {work.copyNodeIds?.length || 0} 个素材节点。</Descriptions.Item>}
                    {work.reviewNote && <Descriptions.Item label="处理说明" span={2}>{work.reviewNote}</Descriptions.Item>}
                </Descriptions>
                {pending && work.remixRequested && <>
                    <Space wrap>
                        {copyHref ? <Button href={copyHref} target="_blank" rel="noreferrer">打开审核试用副本</Button>
                            : <Button onClick={() => void preview()} loading={creating}>创建审核试用副本</Button>}
                    </Space>
                    <Checkbox disabled={!work.previewed && !copyHref} checked={allowRemix} onChange={(e) => setAllowRemix(e.target.checked)}>已核实复用许可并试开本次投稿版本，允许创建同款</Checkbox>
                </>}
                <Space wrap>
                    {pending && <>
                        <Button type="primary" onClick={() => choose("approve")} disabled={!work.displayConsent}>{reviewLabels.approve}</Button>
                        <Button onClick={() => choose("return")}>{reviewLabels.return}</Button>
                        <Button danger onClick={() => choose("reject")}>{reviewLabels.reject}</Button>
                    </>}
                    {published && <>
                        <Button onClick={() => choose(work.featured ? "unfeature" : "feature")}>{reviewLabels[work.featured ? "unfeature" : "feature"]}</Button>
                        {work.remixEnabled && <Button onClick={() => choose("disableRemix")}>{reviewLabels.disableRemix}</Button>}
                        <Button danger onClick={() => choose("unpublish")}>{reviewLabels.unpublish}</Button>
                    </>}
                </Space>
            </Space>
            <Modal open={Boolean(action)} title={action && reviewLabels[action]} okText="确认" cancelText="返回"
                onCancel={() => setAction(undefined)} onOk={() => void review()} confirmLoading={saving}
                okButtonProps={{ disabled: Boolean(reasonRequired && !note.trim()) }}>
                {action === "approve" && <Typography.Paragraph>{allowRemix ? "作品公开展示，并开放一键同款。" : "作品公开展示，观众可以浏览成片。"} </Typography.Paragraph>}
                {action === "unpublish" && <Typography.Paragraph>封面、作品页和新同款入口将从公开广场撤下。</Typography.Paragraph>}
                {action === "disableRemix" && <Typography.Paragraph>作品继续在广场展示，停止创建新的同款副本。</Typography.Paragraph>}
                <label htmlFor="plaza-review-note">{reasonRequired ? "处理原因（必填）" : "处理说明（选填）"}</label>
                <Input.TextArea id="plaza-review-note" value={note} onChange={(e) => setNote(e.target.value)} rows={3} maxLength={1000} />
            </Modal>
        </Modal>
    );
}
