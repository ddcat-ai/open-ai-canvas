import { useQuery } from "@tanstack/react-query";
import { Alert, App, Button, Checkbox, Form, Input, Modal, Select, Space } from "antd";
import { useState } from "react";

import { updatePlazaSubmission, type PlazaSubmission, type PlazaSubmissionInput } from "@/services/api/plaza";
import { getRemoteCanvasProject, listRemoteCanvasProjects } from "@/services/api/user-data";
import { isResourceUrl, resourceIdFromStorageKey } from "@/services/api/resources";

export function CandidateDraftEditor({ work, onClose, onSubmitted }: { work: PlazaSubmission; onClose: () => void; onSubmitted: () => void }) {
    const { message } = App.useApp();
    const [form] = Form.useForm<PlazaSubmissionInput>();
    const [saving, setSaving] = useState(false);
    const remix = Form.useWatch("remixRequested", form);
    const projectId = Form.useWatch("projectId", form);
    const projects = useQuery({ queryKey: ["plaza-admin-personal-canvases"], queryFn: () => listRemoteCanvasProjects(), enabled: Boolean(remix) });
    const graph = useQuery({ queryKey: ["plaza-admin-canvas", projectId], queryFn: () => getRemoteCanvasProject(projectId!), enabled: Boolean(remix && projectId) });
    const nodes = graph.data?.project.nodes || [];
    const mediaNodes = nodes.filter((node) => ["image", "video", "audio"].includes(node.type));
    const focusOptions = nodes.filter((node) => ["image", "video", "audio", "text"].includes(node.type))
        .map((node) => ({ value: node.id, label: node.title || node.id }));
    const copyOptions = mediaNodes.filter(({ metadata }) => resourceIdFromStorageKey(metadata?.storageKey) || resourceIdFromStorageKey(metadata?.content) || isResourceUrl(metadata?.content))
        .map((node) => ({ value: node.id, label: node.title || node.id }));
    const initial: PlazaSubmissionInput = {
        title: work.title, description: work.description, category: work.category, author: work.author,
        sourcePlatform: work.sourcePlatform, sourceUrl: work.sourceUrl, mediaType: work.mediaType,
        coverUrl: work.coverUrl, mediaUrl: work.mediaUrl, displayConsent: work.displayConsent,
        rightsNote: work.rightsNote, remixRequested: work.remixRequested, projectId: work.projectId,
        focusNodeId: work.focusNodeId, copyNodeIds: work.copyNodeIds,
    };

    const submit = async (values: PlazaSubmissionInput) => {
        setSaving(true);
        try {
            await updatePlazaSubmission(work.id, {
                ...values, mediaType: work.mediaType, projectId: values.remixRequested ? values.projectId : undefined,
                focusNodeId: values.remixRequested ? values.focusNodeId : undefined, copyNodeIds: values.remixRequested ? values.copyNodeIds : [],
            });
            message.success("作品已送审，可在待审核列表核对并上架");
            onSubmitted();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "提交审核失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <Modal open title="编辑候选作品并送审" width={720} onCancel={onClose} okText="提交审核" onOk={() => form.submit()} okButtonProps={{ loading: saving }}>
            <Form layout="vertical" form={form} initialValues={initial} onFinish={submit}>
                <Form.Item name="title" label="作品名" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item>
                <Form.Item name="description" label="作品简介"><Input.TextArea autoSize={{ minRows: 2, maxRows: 5 }} /></Form.Item>
                <Space wrap align="start">
                    <Form.Item name="category" label="分类" rules={[{ required: true, whitespace: true }]}><Input placeholder="如电商、短剧、广告" /></Form.Item>
                    <Form.Item name="author" label="原作者" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item>
                    <Form.Item name="sourcePlatform" label="来源平台"><Input readOnly /></Form.Item>
                </Space>
                <Form.Item name="sourceUrl" label="原作链接"><Input readOnly /></Form.Item>
                <Space wrap>
                    <Button href={work.sourceUrl} target="_blank" rel="noreferrer">核对原作</Button>
                    <Button href={work.coverUrl} target="_blank" rel="noreferrer">预览封面</Button>
                    <Button href={work.mediaUrl} target="_blank" rel="noreferrer">预览成片</Button>
                </Space>
                <Form.Item name="rightsNote" label="授权依据与范围" rules={[{ required: true, whitespace: true }]}><Input.TextArea placeholder="记录授权方、凭证链接或编号、展示及画布复用范围、有效期" autoSize={{ minRows: 2 }} /></Form.Item>
                <Form.Item name="displayConsent" valuePropName="checked" rules={[{ validator: (_, value) => value ? Promise.resolve() : Promise.reject(new Error("请先核对展示授权")) }]}>
                    <Checkbox>已核对封面和作品的公开展示许可</Checkbox>
                </Form.Item>
                <Form.Item name="remixRequested" valuePropName="checked"><Checkbox>申请开放「一键同款」</Checkbox></Form.Item>
                {remix && <>
                    <Form.Item name="projectId" label="已获准复用的站内画布" rules={[{ required: true, message: "请选择站内画布" }]}>
                        <Select showSearch optionFilterProp="label" placeholder="搜索自己的站内画布" loading={projects.isFetching}
                            options={projects.data?.projects.map((project) => ({ value: project.id, label: project.title }))}
                            onChange={() => form.setFieldsValue({ focusNodeId: undefined, copyNodeIds: [] })} />
                    </Form.Item>
                    {projects.error || graph.error ? <Alert type="error" showIcon title={(projects.error || graph.error)?.message} /> : null}
                    {projectId && <Button href={`/canvas/${encodeURIComponent(projectId)}`} target="_blank" rel="noreferrer">送审前查看关联画布</Button>}
                    <Form.Item name="focusNodeId" label="同款打开后选中的待替换节点" rules={[{ required: true, message: "请选择替换入口" }]}>
                        <Select showSearch optionFilterProp="label" loading={graph.isFetching} options={focusOptions} />
                    </Form.Item>
                    <Form.Item name="copyNodeIds" label="允许复制素材的节点" extra="仅选择取得复用授权的节点，其他素材由使用者替换。">
                        <Select mode="multiple" showSearch optionFilterProp="label" options={copyOptions} />
                    </Form.Item>
                </>}
            </Form>
        </Modal>
    );
}
