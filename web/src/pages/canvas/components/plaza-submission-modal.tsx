import { useEffect, useMemo, useState } from "react";
import { Alert, App, Button, Checkbox, Form, Input, Modal, Select, Spin } from "antd";
import { Upload } from "lucide-react";
import { createPlazaSubmission, listMyPlazaSubmissions, updatePlazaSubmission, type PlazaSubmission, type PlazaSubmissionInput } from "@/services/api/plaza";
import { resourceIdFromStorageKey, uploadResourceFile } from "@/services/api/resources";
import { useUserStore } from "@/stores/use-user-store";
import { CanvasNodeType, type CanvasNodeData, type CanvasConnection } from "@/types/canvas";

type Props = { projectId: string; title: string; nodes: CanvasNodeData[]; connections: CanvasConnection[]; onClose: () => void; beforeSubmit: () => Promise<boolean | void> };
const statuses = { draft: "草稿", pending: "待审核", returned: "待补充", published: "已上架", rejected: "已拒绝", unpublished: "已下架" };

export function PlazaSubmissionModal({ projectId, title, nodes, connections, onClose, beforeSubmit }: Props) {
    const { message } = App.useApp();
    const author = useUserStore((state) => state.user?.displayName || state.user?.username || "");
    const [form] = Form.useForm<PlazaSubmissionInput>();
    const [history, setHistory] = useState<PlazaSubmission[]>([]);
    const [selected, setSelected] = useState<PlazaSubmission>();
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [saving, setSaving] = useState(false);
    const [uploading, setUploading] = useState(false);
    const [uploadedCover, setUploadedCover] = useState<{ value: string; label: string }>();
    const remix = Form.useWatch("remixRequested", form);
    const mediaId = Form.useWatch("mediaResourceId", form);
    const focusId = Form.useWatch("focusNodeId", form);
    const destinations = new Set(connections.map((edge) => edge.toNodeId));
    const inputNodes = nodes.filter((n) => !destinations.has(n.id) && n.metadata?.workflowKind !== "final" && [CanvasNodeType.Image, CanvasNodeType.Video, CanvasNodeType.Audio, CanvasNodeType.Text].some((t) => t === n.type));
    const media = useMemo(
        () =>
            nodes.flatMap((node) => {
                if (node.type !== "image" && node.type !== "video" && node.type !== "audio") return [];
                const value = resourceIdFromStorageKey(node.metadata?.storageKey) || /^\/api\/resources\/([\w-]+)\/file(?:[?#]|$)/.exec(node.metadata?.content || "")?.[1];
                return value ? [{ value, label: node.title || node.id, id: node.id, type: node.type }] : [];
            }),
        [nodes],
    );
    const covered = media.filter((item) => item.type === "image");
    const edition = selected && (selected.status === "returned" || selected.status === "draft");
    const editable = !selected || Boolean(edition);
    useEffect(() => {
        const abort = new AbortController();
        listMyPlazaSubmissions(abort.signal)
            .then((items) => setHistory(items.filter((item) => item.projectId === projectId && !item.candidateId)))
            .catch((err) => {
                if (!abort.signal.aborted) setError(err instanceof Error ? err.message : "读取投稿记录失败");
            })
            .finally(() => {
                if (!abort.signal.aborted) setLoading(false);
            });
        return () => abort.abort();
    }, [projectId]);

    const choose = (id: string) => {
        const item = history.find((work) => work.id === id);
        form.resetFields();
        setUploadedCover(undefined);
        setSelected(item);
        if (item) {
            form.setFieldsValue({ ...item, copyNodeIds: item.copyNodeIds || [], displayConsent: false });
            if (item.coverResourceId && !covered.some((entry) => entry.value === item.coverResourceId)) setUploadedCover({ value: item.coverResourceId, label: "此前提交的封面" });
        }
    };
    const upload = async (file: File) => {
        setUploading(true);
        try {
            const resource = await uploadResourceFile(file, "image", { fileName: file.name });
            setUploadedCover({ value: resource.id, label: file.name });
            form.setFieldValue("coverResourceId", resource.id);
        } catch (err) {
            message.error(err instanceof Error ? err.message : "封面上传失败");
        } finally {
            setUploading(false);
        }
    };
    const send = async (values: PlazaSubmissionInput) => {
        if (!editable || saving || uploading) return;
        setSaving(true);
        try {
            if ((await beforeSubmit()) === false) throw new Error("画布尚未保存，确认保存后再提交");
            const selectedMedia = media.find((entry) => entry.value === values.mediaResourceId);
            if (!selectedMedia || selectedMedia.type === "audio") throw new Error("请选择画布中已上传的成片或图片");
            const input: PlazaSubmissionInput = {
                ...values,
                mediaType: selectedMedia.type === "video" ? "video" : "image",
                projectId,
                sourcePlatform: "影策原创",
                rightsNote: values.rightsNote.trim(),
                remixRequested: Boolean(values.remixRequested),
                displayConsent: Boolean(values.displayConsent),
                copyNodeIds: values.remixRequested ? values.copyNodeIds || [] : [],
                focusNodeId: values.remixRequested ? values.focusNodeId : undefined,
            };
            if (edition && selected) await updatePlazaSubmission(selected.id, input);
            else await createPlazaSubmission(input);
            message.success("作品已提交审核");
            onClose();
        } catch (err) {
            message.error(err instanceof Error ? err.message : "投稿失败");
        } finally {
            setSaving(false);
        }
    };
    const choices = (items: typeof media) => Array.from(new Map(items.map((item) => [item.value, { value: item.value, label: item.label }])).values());
    return (
        <Modal open title="发布到灵感广场" width={590} onCancel={onClose} footer={null} closable={!saving && !uploading} keyboard={!saving && !uploading} maskClosable={!saving && !uploading}>
            <Spin spinning={loading}>
                {error && <Alert type="error" message={error} showIcon />}
                {history.length > 0 && (
                    <Form.Item label="本画布的投稿">
                        <Select aria-label="选择投稿记录" value={selected?.id || ""} onChange={choose} options={[{ value: "", label: "新建投稿" }, ...history.map((item) => ({ value: item.id, label: `${item.title} · ${statuses[item.status]}` }))]} />
                    </Form.Item>
                )}
                {selected && <Alert className="mb-4" type={selected.status === "returned" ? "warning" : "info"} showIcon message={statuses[selected.status]} description={selected.reviewNote} />}
                <Form form={form} layout="vertical" onFinish={send} disabled={!editable || saving} initialValues={{ title, category: "", author, description: "", remixRequested: false, rightsNote: "", displayConsent: false }}>
                    <Form.Item name="title" label="作品名称" rules={[{ required: true, whitespace: true }]}>
                        <Input maxLength={180} />
                    </Form.Item>
                    <div className="grid gap-x-4 sm:grid-cols-2">
                        <Form.Item name="category" label="分类" rules={[{ required: true, whitespace: true }]}>
                            <Input maxLength={70} placeholder="如电商、广告、短剧" />
                        </Form.Item>
                        <Form.Item name="author" label="作者署名" rules={[{ required: true, whitespace: true }]}>
                            <Input maxLength={150} />
                        </Form.Item>
                    </div>
                    <Form.Item name="description" label="作品简介">
                        <Input.TextArea rows={2} maxLength={2000} />
                    </Form.Item>
                    <Form.Item name="mediaResourceId" label="展示成片或图片" rules={[{ required: true, message: "请选择画布中的成片或图片" }]}>
                        <Select
                            options={choices(media.filter((item) => item.type !== "audio"))}
                            placeholder="选择已上传到个人空间的画布节点"
                            onChange={(value) => {
                                if (!form.getFieldValue("coverResourceId") && covered.some((item) => item.value === value)) form.setFieldValue("coverResourceId", value);
                            }}
                        />
                    </Form.Item>
                    <Form.Item name="coverResourceId" label="作品封面" rules={[{ required: true, message: "请选择或上传一张封面" }]}>
                        <Select options={[...choices(covered), ...(uploadedCover ? [uploadedCover] : [])]} placeholder="选择画布中的图片，或上传封面" />
                    </Form.Item>
                    {editable && (
                        <label className="mb-4 inline-flex cursor-pointer items-center gap-2 text-sm">
                            <Upload size={15} />
                            {uploading ? "正在上传封面…" : "上传封面"}
                            <input
                                type="file"
                                className="sr-only"
                                accept="image/png,image/jpeg,image/webp,image/gif,image/avif"
                                disabled={uploading || saving}
                                onChange={(event) => {
                                    const file = event.target.files?.[0];
                                    event.target.value = "";
                                    if (file) void upload(file);
                                }}
                            />
                        </label>
                    )}
                    <Form.Item name="remixRequested" valuePropName="checked">
                        <Checkbox>同时申请开放「一键同款」</Checkbox>
                    </Form.Item>
                    {remix && (
                        <>
                            <Form.Item name="focusNodeId" label="打开同款时先替换哪个节点" rules={[{ required: true, message: "请选择可替换的输入节点" }]}>
                                <Select
                                    options={inputNodes.map((n) => ({ value: n.id, label: n.title || n.id }))}
                                    onChange={(id) =>
                                        form.setFieldValue(
                                            "copyNodeIds",
                                            (form.getFieldValue("copyNodeIds") || []).filter((nodeId: string) => nodeId !== id),
                                        )
                                    }
                                    placeholder="选择没有上游连线的输入节点"
                                />
                            </Form.Item>
                            <Form.Item name="copyNodeIds" label="允许复制的媒体节点" extra="所选媒体会保存到使用者自己的画布。其他媒体在副本中留空，提示词、节点设置与连线随副本带入。">
                                <Select mode="multiple" allowClear options={media.filter((n) => n.id !== focusId).map((n) => ({ value: n.id, label: n.label }))} placeholder="可留空，由使用者自行替换素材" />
                            </Form.Item>
                        </>
                    )}
                    <Form.Item name="rightsNote" label="授权说明" rules={[{ required: true, whitespace: true, message: "请写明原创情况或授权依据" }]}>
                        <Input.TextArea rows={2} maxLength={3000} placeholder="说明作品、封面及所选素材的创作归属或许可范围" />
                    </Form.Item>
                    <Form.Item name="displayConsent" valuePropName="checked" rules={[{ validator: (_, value) => (value ? Promise.resolve() : Promise.reject(new Error("请确认署名和展示许可"))) }]}>
                        <Checkbox>我已核对署名，有权授权本站展示作品及封面{remix ? "，并允许用户复制本次选定的画布内容和素材" : ""}。</Checkbox>
                    </Form.Item>
                    {editable && (
                        <Button htmlType="submit" type="primary" disabled={Boolean(error) || loading || uploading || !mediaId} loading={saving}>
                            {edition ? "修改并重新送审" : "提交审核"}
                        </Button>
                    )}
                </Form>
            </Spin>
        </Modal>
    );
}
