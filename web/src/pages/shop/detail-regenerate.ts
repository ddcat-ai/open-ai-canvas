import { createClientUUID } from "@/lib/client-id";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { submissionStorageForScope } from "@/lib/localforage-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/lib/user-scope";
import { assertCommerceClaimsGrounded } from "@/pages/ecommerce/planner";
import { assertCommerceImageReferenceCapacity, commerceGenerationRatio, commerceImageParameters, commerceImagePrompt, commerceImageReferences, commerceRegenerationVariation, manuallyEditedCommerceImage } from "@/pages/ecommerce/workflow";
import { getEcommerceProject, listEcommerceRounds, projectDraft, projectPlan, regenerateEcommerceExecutionImage, type EcommerceDraft, type EcommercePlan, type EcommercePlanImage, type EcommerceProject, type EcommerceRound } from "@/services/api/ecommerce";
import type { GenerationTask } from "@/services/api/task-center";
import { detailProjectCache } from "./detail-project-cache";
import { submitDetailImage } from "./detail-image-recovery";
import { logicalModelIDForConfig, modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";

/** 详情图里一张已出图的方案：在当前方案里，或在某个历史轮次里。 */
export type DetailPlanSource = { project: EcommerceProject; plan: EcommercePlan; image: EcommercePlanImage; round: EcommerceRound | null };

/** 按出图任务 ID 找到这张图的方案（当前方案优先，再翻历史轮次）。还没写进方案的屏（策划仍在保存）返回 null。 */
export async function findDetailPlanImage(projectId: string, taskId: string): Promise<DetailPlanSource | null> {
    const project = await getEcommerceProject(projectId);
    const plan = projectPlan(project);
    const active = plan?.images.find((image) => image.taskId === taskId);
    if (plan && active) return { project, plan, image: active, round: null };
    let before: number | undefined;
    for (let page = 0; page < 20; page++) {
        const result = await listEcommerceRounds(project.id, { limit: 50, before });
        const round = result.rounds.find((item) => item.plan?.images.some((entry) => entry.taskId === taskId));
        if (round?.plan) return { project, plan: round.plan, image: round.plan.images.find((entry) => entry.taskId === taskId)!, round };
        if (!result.hasMore || !result.rounds.length) break;
        before = result.rounds[result.rounds.length - 1].ordinal;
    }
    return null;
}

export type DetailRegenerateEdit = { prompt: string; copy: string; imageModel: string; ratio: string; resolution: string };

export async function completeDetailEditAttempt(projectId: string, imageId: string, taskId: string) {
    const storage = submissionStorageForScope(getActiveUserScope());
    const key = `detail-edit-attempt:${projectId}:${imageId}`;
    const raw = await storage.getItem(key);
    if (raw && (JSON.parse(String(raw)) as { taskId?: string }).taskId === taskId) await storage.removeItem(key);
}

/**
 * Build references for an in-place detail edit:
 * - Image 1 is always the selected generated output being edited.
 * - Images 2..K (up to 4, bounded by model maxImages) are the original product
 *   photos from the draft so the model anchors product shape/color/logo and
 *   does not drift or deform the product on repeated edits.
 */
export function editDetailReferences(draft: EcommerceDraft, image: EcommercePlanImage | undefined, resourceId: string, maxImages: number) {
    const refs: Array<{ resourceId: string; kind: "image"; role: "reference" }> = [{ resourceId, kind: "image", role: "reference" }];
    const noProduct = image?.productView === "none" || image?.referenceScreen?.productView === "none";
    const room = Math.min(4, Math.max(0, maxImages - 1));
    if (noProduct || room <= 0) return refs;
    const seen = new Set([resourceId]);
    const skuResource = image?.skuId ? draft.skus.find((sku) => sku.id === image.skuId)?.resourceId : undefined;
    const candidates = [
        ...draft.references.filter((ref) => ref.role === "primary"),
        ...draft.references.filter((ref) => ref.role === "detail"),
        ...draft.references.filter((ref) => ref.role === "sku" && (!skuResource || ref.resourceId === skuResource)),
        ...draft.references.filter((ref) => ref.role === "package" || ref.role === "logo"),
    ];
    for (const ref of candidates) {
        if (!ref.resourceId || seen.has(ref.resourceId)) continue;
        seen.add(ref.resourceId);
        refs.push({ resourceId: ref.resourceId, kind: "image", role: "reference" });
        if (refs.length >= 1 + room) break;
    }
    return refs;
}

/** Edit the actual selected output while anchoring original product identity when available. */
export async function editDetailImage(
    config: AiConfig,
    source: DetailPlanSource,
    resourceId: string,
    instruction: string,
    clientSubmissionId: string,
    options?: { editedPrompt?: string },
): Promise<{ task: GenerationTask; project: EcommerceProject }> {
    if (!resourceId || !instruction.trim() || !clientSubmissionId) throw new Error("请先选择图片并填写修改内容");
    const original = source.image;
    const draft = original.sourceDraft || projectDraft(source.project);
    const profile = modelCapabilityConfigFor(config, original.imageModel).image;
    if (!profile || profile.references.maxImages < 1) throw new Error("当前模型不支持参考图片编辑，请先更换图片模型");
    if (!profile.size.values.includes(original.ratio) || (profile.resolution.supported && !profile.resolution.values.includes(original.resolution))) throw new Error("原图规格已不受当前模型支持，请先更新模型与规格");
    const parameters = commerceImageParameters(profile, original.ratio, original.resolution);
    const references = editDetailReferences(draft, original, resourceId, profile.references.maxImages);
    const logicalModelId = logicalModelIDForConfig({ ...config, model: original.imageModel });
    const scope = getActiveUserScope();
    if (!scope || scope === "guest") throw new Error("请登录后修改图片");
    const storage = submissionStorageForScope(scope);
    const attemptKey = `detail-edit-attempt:${source.project.id}:${original.id}`;
    const signature = JSON.stringify([resourceId, instruction, original.imageModel, parameters, references.map((r) => r.resourceId)]);
    const savedAttempt = await storage.getItem(attemptKey);
    const previous = savedAttempt ? (JSON.parse(String(savedAttempt)) as { signature: string; id: string }) : null;
    const submissionId = previous?.signature === signature ? previous.id : clientSubmissionId;
    // Preserve the receipt identity across closing/reopening after an uncertain
    // network response. Failure to persist aborts before a billable request.
    await storage.setItem(attemptKey, JSON.stringify({ signature, id: submissionId }));
    if (getActiveUserScope() !== scope) throw new Error("账号已切换，请重新打开图片");
    const identityLock = [draft.geometryLock && `外观几何锁：${draft.geometryLock}`, draft.printedTexts && `商品原包装印字：${draft.printedTexts}`, draft.lockedDetails && `必须保留细节：${draft.lockedDetails}`].filter(Boolean).join("\n");
    const preamble =
        references.length > 1
            ? `【输入图分工】输入图 1 是需要局部修改的当前成片；输入图 2${references.length > 2 ? ` 至 ${references.length}` : ""} 是商品原始实拍图（唯一商品外观身份锚点）。严格以输入图 1 为基础执行下方局部修改，并对照原商品实拍图锁定商品真实外形轮廓、自然高宽比、部件数量、颜色与原包装印字，严禁在改图过程中让产品拉伸、压扁、变形、走色、增删部件或破坏商品标识。保持未指定区域的尺寸比例、布局、场景与光照不变。保留文字原有字体家族风格、字重、笔画、颜色、字号、倾斜角和基线；无法复现原字体时匹配最接近的字形，不要统一替换成默认黑体。删除文字时修复下方背景纹理，不留色块。${identityLock ? `\n${identityLock}` : ""}`
            : `对提供的这张原始成片进行局部修改，输出一张完整图片。保持原图尺寸比例、布局、商品身份、场景、光照及未指定区域不变。保留文字原有字体家族风格、字重、笔画、颜色、字号、倾斜角和基线；无法复现原字体时匹配最接近的字形，不要统一替换成默认黑体。删除文字时修复下方背景纹理，不留色块。`;
    const patch: Partial<EcommercePlanImage> = options?.editedPrompt !== undefined ? { prompt: options.editedPrompt, manualPrompt: true } : {};
    const result = await submitDetailImage(
        {
            ecommerceProjectId: source.project.id,
            clientSubmissionId: submissionId,
            kind: "image",
            prompt: `${preamble}\n\n${instruction.trim()}`,
            model: modelOptionName(original.imageModel),
            ...(logicalModelId ? { logicalModelId } : { channelId: resolveModelChannel(config, original.imageModel).id }),
            parameters,
            references,
        },
        original,
        source.round?.id,
        patch,
    );
    await storage.setItem(attemptKey, JSON.stringify({ signature, id: submissionId, taskId: result.task.id }));
    return result;
}

/**
 * 在详情图页直接重新生成一张：
 * - 当前方案且属于服务端执行的详情图（参考创作文字层 v1 / 自由创作 / 自动套餐）统一走后端重绘接口，
 *   确保参考文字层合成合同（compose + finalize）与自由创作商品身份隔离不被绕过；
 * - 历史轮次或旧版非服务端执行项目仍沿用前端单张重绘路径。
 */
export async function regenerateDetailImage(config: AiConfig, source: DetailPlanSource, edit: DetailRegenerateEdit): Promise<{ task: GenerationTask; project: EcommerceProject }> {
    const { plan, image: original, round } = source;
    const draft = original.sourceDraft || projectDraft(source.project);
    let edited: EcommercePlanImage = { ...original, prompt: edit.prompt.trim(), copy: edit.copy, imageModel: edit.imageModel, ratio: edit.ratio, resolution: edit.resolution };
    if (!edited.prompt) throw new Error("提示词不能为空");
    const profile = modelCapabilityConfigFor(config, edited.imageModel).image;
    if (!profile) throw new Error("所选模型不能生成图片，请换一个模型");
    const allowCustomRatio = Boolean(profile.size.allowCustom && original.referenceScreen?.textLayerVersion === 1);
    if ((!allowCustomRatio && !profile.size.values.includes(edited.ratio)) || (profile.resolution.supported && !profile.resolution.values.includes(edited.resolution))) throw new Error("当前模型不支持所选比例或分辨率");
    const generated = { ...edited, ratio: commerceGenerationRatio(config, draft, edited) };
    const logicalModelId = logicalModelIDForConfig({ ...config, model: edited.imageModel });
    const useServerExecution = !round && (original.referenceScreen?.textLayerVersion === 1 || Boolean(draft.autoPackage && draft.execution && !draft.execution.kind));
    if (useServerExecution) {
        const session = captureUserSession();
        const { scope } = session;
        if (!scope || scope === "guest") throw new Error("请登录后重新生成图片");
        const storage = submissionStorageForScope(scope);
        const key = `detail-server-regenerate:${source.project.id}:${original.id}`;
        const request = {
            imageId: original.id,
            taskId: original.taskId,
            prompt: edited.prompt,
            copy: edited.copy,
            imageModel: edited.imageModel,
            model: modelOptionName(edited.imageModel),
            ...(logicalModelId ? { logicalModelId } : { channelId: resolveModelChannel(config, edited.imageModel).id }),
            ratio: generated.ratio,
            resolution: generated.resolution,
        };
        const signature = JSON.stringify(request);
        const raw = await storage.getItem(key);
        assertCurrentUserSession(session);
        const previous = raw ? (JSON.parse(String(raw)) as { signature: string; id: string }) : undefined;
        const id = previous?.signature === signature ? previous.id : createClientUUID();
        if (!id) throw new Error("原任务提交编号缺失，请先查看任务记录");
        const receipt = JSON.stringify({ signature, id });
        await storage.setItem(key, receipt);
        assertCurrentUserSession(session);
        const result = await regenerateEcommerceExecutionImage(source.project.id, { ...request, clientSubmissionId: id });
        assertCurrentUserSession(session);
        detailProjectCache.remember(scope, [result.project]);
        await detailProjectCache.flush(scope);
        if ((await storage.getItem(key)) === receipt) await storage.removeItem(key);
        assertCurrentUserSession(session);
        return result;
    }
    edited = manuallyEditedCommerceImage(original, edited);
    assertCommerceClaimsGrounded({ ...plan, images: [edited] }, draft, { hardOnly: true });
    const index = Math.max(0, original.referenceScreen ? original.referenceScreen.screenIndex - 1 : plan.images.findIndex((item) => item.id === original.id));
    const refs = commerceImageReferences(draft, edited, index, false);
    assertCommerceImageReferenceCapacity(refs.length, profile.references.maxImages);
    const parameters = commerceImageParameters(profile, generated.ratio, generated.resolution);
    // 提示词没改时要求换一版，否则同一提示词会出几乎相同的图。
    const variation = original.prompt === edited.prompt ? `\n\n${commerceRegenerationVariation(draft, edited)}` : "";
    // Older clients recorded the request ID before submitting, without the full image receipt.
    const session = captureUserSession();
    const storage = submissionStorageForScope(session.scope);
    const legacyKey = `detail-regenerate:${source.project.id}:${original.id}`;
    const raw = await storage.getItem(legacyKey);
    assertCurrentUserSession(session);
    const attempt = raw ? (JSON.parse(raw) as { signature: string; id: string }) : undefined;
    const signature = JSON.stringify([original.taskId, edit]);
    if (attempt?.signature === signature && !attempt.id) throw new Error("原任务提交编号缺失，请先查看任务记录");
    const previousId = attempt?.signature === signature ? attempt.id : undefined;
    const result = await submitDetailImage(
        {
            ecommerceProjectId: source.project.id,
            ...(previousId ? { clientSubmissionId: previousId } : {}),
            kind: "image",
            prompt: `${commerceImagePrompt(draft, generated, original.sourceDraft ? draft.productName : plan.productSummary, original.sourceDraft && !generated.referenceScreen ? original.prompt : plan.visualStrategy, parameters, plan.images)}${variation}`,
            model: modelOptionName(edited.imageModel),
            ...(logicalModelId ? { logicalModelId } : { channelId: resolveModelChannel(config, edited.imageModel).id }),
            parameters,
            references: refs.map((ref) => ({ resourceId: ref.resourceId, kind: "image" as const, role: "reference" as const })),
        },
        original,
        round?.id,
        { ...edited, sourceDraft: original.sourceDraft },
        JSON.stringify([original.taskId, edited, draft, plan.productSummary, plan.visualStrategy, refs.map((ref) => ref.resourceId), parameters]),
    );
    if (previousId && (await storage.getItem(legacyKey)) === raw) await storage.removeItem(legacyKey);
    return result;
}
