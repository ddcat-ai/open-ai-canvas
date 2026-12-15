import { useQuery } from "@tanstack/react-query";

import { imagePromptReferences } from "@/components/ui/reference-prompt-textarea";
import { buildImageResolutionOptions, imageResolutionOption } from "@/lib/image-resolution-tiers";
import { imageQualityForTier, imageResolutionTiers, imageResolutionUsesQuality, imageSizePresets, imageTierAvailable } from "@/lib/image-size-presets";
import { modelCapabilityConfigFor, type ImageCapabilityConfig } from "@/lib/model-capabilities";
import { systemModelQuoteRequest } from "@/lib/model-pricing";
import { getActiveUserScope } from "@/lib/user-scope";
import { imageSizeLabel } from "@/pages/ecommerce/catalog";
import { prepareCommerceReferenceViews } from "@/pages/ecommerce/long-reference-media";
import { activeCommerceReferences } from "@/pages/ecommerce/model-context";
import { commerceInputSignature, plannerPrompt } from "@/pages/ecommerce/planner";
import { assertCommerceImageReferenceCapacity, commerceImageParameters, commerceRequiredImageReferenceCount } from "@/pages/ecommerce/workflow";
import { emptyEcommerceDraft, packageProductFields, type EcommerceDraft, type EcommercePackageProduct, type EcommercePackageRecognition, type EcommercePackageSlot, type EcommerceReference } from "@/services/api/ecommerce";
import { parseBackendGenerationResult, prepareBackendGenerationTask } from "@/services/api/generation-task";
import { quoteModel, type ModelQuoteRequest } from "@/services/api/logical-models";
import { resourceStorageKey } from "@/services/api/resources";
import { createGenerationTask, type GenerationTask } from "@/services/api/task-center";
import { logicalModelIDForConfig, modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";

import { retryStoredDetailRequest, sendDetailRequest } from "./detail-outbox";
import { nearestRatio } from "./shop-edits";

const detailMentionPattern = /@(?:商品图|参考图)\d+/g;
export const PACKAGE_PRODUCT_LIMIT = 14;
export const PACKAGE_REFERENCE_LIMIT = 14;
export const PACKAGE_OUTPUT_LIMIT = 20;
export const PACKAGE_RECOGNITION_CREDITS = 0.3;
export const stripOutline = (slots: EcommercePackageSlot[]) => slots.map(({ kind, ratio }) => ({ kind, ratio }));

export function hasDetailLongReference(references: readonly EcommerceReference[]) {
    return references.some(({ width, height }) => Boolean(width && height && height / width > 2.5));
}

export function recognitionImagesMatch(previous: EcommerceDraft, current: EcommerceDraft) {
    const same = (a: EcommerceReference[] = [], b: EcommerceReference[] = []) => a.length === b.length && a.every((item, index) => item.resourceId === b[index].resourceId);
    return same(previous.references, current.references) && same(previous.layoutReferences, current.layoutReferences);
}

export function detailPromptReferences(draft: EcommerceDraft) {
    return [...imagePromptReferences(draft.references, "商品图"), ...imagePromptReferences(draft.layoutReferences || [], "参考图")];
}

export function updateDetailPromptReferences(previous: EcommerceDraft, next: EcommerceDraft) {
    const before = detailPromptReferences(previous);
    const after = detailPromptReferences(next);
    const instruction = next.instruction.replace(detailMentionPattern, (token) => {
        const item = before.find((ref) => `@${ref.label}` === token);
        if (!item) return token;
        const group = item.label.replace(/\d+$/, "");
        const target = after.find((ref) => ref.resourceId === item.resourceId && ref.label.startsWith(group));
        return target ? `@${target.label}` : "";
    });
    return reconcilePackageRecognition({ ...next, instruction });
}

export function packageProduct(draft: EcommerceDraft): EcommercePackageProduct {
    const { productName, category, brand, materials, specifications, packaging, audience, scene, claims, stylePrompt, geometryLock, printedTexts, productRecognition } = draft;
    return { productName, category, brand, materials, specifications, packaging, audience, scene, claims, style: stylePrompt, geometryLock, printedTexts, productRecognition };
}

export function withPackageProduct(draft: EcommerceDraft, product: EcommercePackageProduct): EcommerceDraft {
    const { style, geometryLock, printedTexts, productRecognition, ...fields } = product;
    return { ...draft, ...fields, stylePrompt: style.trim(), geometryLock, printedTexts, productRecognition };
}

export function clearPackageProduct(draft: EcommerceDraft): EcommerceDraft {
    const empty = emptyEcommerceDraft();
    const { description, colors, dimensions, pricePosition, lockedDetails, skus } = empty;
    return withPackageProduct({ ...draft, description, colors, dimensions, pricePosition, lockedDetails, skus }, packageProduct(empty));
}

// Only hand-entered values are evidence for a fresh recognition. Old drafts
// have no provenance for visible fields, so keep those but discard hidden hints.
export function withoutPackageRecognition(draft: EcommerceDraft): EcommerceDraft {
    const product = packageProduct(draft);
    for (const field of packageProductFields) {
        if (product.productRecognition?.generatedFields.includes(field)) product[field] = "";
    }
    return withPackageProduct(draft, { ...product, geometryLock: undefined, printedTexts: undefined, productRecognition: undefined });
}

export function reconcilePackageRecognition(draft: EcommerceDraft): EcommerceDraft {
    const ids = draft.productRecognition?.resourceIds;
    if (!ids) return draft.geometryLock || draft.printedTexts ? withoutPackageRecognition(draft) : draft;
    if (ids.length && ids.length === draft.references.length && ids.every((id, index) => id === draft.references[index].resourceId)) return draft;
    const clean = withoutPackageRecognition(draft);
    return { ...clean, autoPackage: draft.autoPackage && { slots: stripOutline(draft.autoPackage.slots) } };
}

export function packageModelOptions(profile: ImageCapabilityConfig | undefined, selectedResolution: string) {
    if (!profile) return { sizes: ["auto"], defaultSize: "auto", resolutions: [], resolution: "auto" };
    const sizes = profile.size.parameter === "none" ? ["auto"] : profile.size.values.length ? profile.size.values : [profile.size.default || "auto"];
    const pixels = profile.size.parameter === "size" ? Array.from(new Map([...buildImageResolutionOptions(sizes), ...imageSizePresets(profile).filter((preset) => sizes.includes(preset.size))].map((preset) => [preset.size, preset])).values()) : [];
    const byQuality = imageResolutionUsesQuality(profile);
    const explicit = profile.resolution.supported && profile.resolution.values.length > 0;
    const aspectPresets = profile.size.parameter === "aspect_ratio" && !profile.size.allowCustom ? profile.size.presets || [] : [];
    const declaredResolutions = explicit
        ? profile.resolution.values
        : byQuality
          ? imageResolutionTiers(profile).filter((tier) => imageTierAvailable(profile, tier))
          : pixels.length
            ? [...new Set([...(sizes.includes("auto") ? ["auto"] : []), ...pixels.map((preset) => preset.tier)])]
            : [];
    const resolutions = aspectPresets.length ? declaredResolutions.filter((tier) => tier === "auto" || aspectPresets.some((preset) => preset.tier.toLowerCase() === tier.toLowerCase() && sizes.includes(preset.ratio))) : declaredResolutions;
    const matchingTier = (value: string) => resolutions.find((option) => option.toLowerCase() === value.toLowerCase());
    const selected = matchingTier(selectedResolution);
    const defaultPixel = imageResolutionOption(pixels, profile.size.default)?.tier;
    const defaultResolution = explicit ? profile.resolution.default : defaultPixel || "";
    const resolution = selected || matchingTier("2k") || matchingTier(defaultResolution) || resolutions[0] || "auto";
    const workingTier = resolution.toLowerCase();
    const tierSizes = pixels.filter((preset) => preset.tier.toLowerCase() === workingTier).map((preset) => preset.size);
    let available = sizes;
    if (!explicit && pixels.length) {
        available = workingTier === "auto" ? sizes.filter((size) => size === "auto" || !/^\d+x\d+$/i.test(size)) : tierSizes;
    } else if (tierSizes.length && profile.size.presets?.length) {
        available = sizes.filter((size) => tierSizes.includes(size) || size === "auto");
    } else if (aspectPresets.length && workingTier !== "auto") {
        available = sizes.filter((size) => size === "auto" || aspectPresets.some((preset) => preset.tier.toLowerCase() === workingTier && preset.ratio === size));
    }
    const defaultSize = available.includes(profile.size.default) ? profile.size.default : available[0] || "auto";
    return { sizes: available.length ? available : [defaultSize], defaultSize, resolutions, resolution };
}

export function packageSlots(draft: EcommerceDraft, sizes: string[], defaultSize = sizes[0] || "auto"): EcommercePackageSlot[] {
    const saved = draft.autoPackage?.slots || [];
    const main = saved.filter((slot) => slot.kind === "main");
    const detail = saved.filter((slot) => slot.kind === "detail");
    const defaultMain = sizes.find((size) => imageSizeLabel(size) === "1:1") || defaultSize;
    const defaultDetail = sizes.find((size) => imageSizeLabel(size) === "3:4") || sizes.find((size) => imageSizeLabel(size) === "2:3") || defaultMain;
    const create = (kind: EcommercePackageSlot["kind"], count: number, values: EcommercePackageSlot[], fallback: string | ((index: number) => string)) =>
        Array.from({ length: count }, (_, index) => {
            const previous = values[index];
            const ratio = previous && (sizes.includes(previous.ratio) ? previous.ratio : sizes.find((size) => imageSizeLabel(size) === imageSizeLabel(previous.ratio)));
            return { ...previous, kind, ratio: ratio || (typeof fallback === "function" ? fallback(index) : fallback) };
        });

    if (draft.imageType === "main") return create("main", 1, main, defaultMain);
    if (draft.imageType === "detail") {
        const layouts = draft.layoutReferences || [];
        if (draft.detailCreationMode === "free") return create("detail", Math.min(PACKAGE_OUTPUT_LIMIT, Math.max(1, detail.length || draft.count || 10)), detail, defaultDetail);
        // The original Agent workspace plans a user-selected number of slots.
        // Only the shop's measured-screen mode requires an analysis receipt.
        if (!draft.detailCreationMode && draft.typeOptions?.detailCreationMode === "reference") {
            const minimum = hasDetailLongReference(layouts) ? layouts.length : 1;
            const count = Math.min(PACKAGE_OUTPUT_LIMIT, Math.max(minimum, detail.length || layouts.length || 1));
            return create("detail", count, detail, (index) => nearestRatio(layouts[index]?.width, layouts[index]?.height, sizes, defaultDetail));
        }
        return draft.autoPackage?.referenceTaskId && layouts.length ? detail : [];
    }
    return [...create("main", saved.length ? main.length : 5, main, defaultMain), ...create("detail", saved.length ? detail.length : 5, detail, defaultDetail)];
}

// Keep the measured reference ratio. Unsupported fixed ratios block admission;
// they must not silently turn every section into a 9:16 poster.
export function referenceOutputSlots(slots: EcommercePackageSlot[], profile: ImageCapabilityConfig | undefined, sizes: string[], resolution: string) {
    let error = "";
    const dimensions = (value: string) => value.split(/[:x]/).map(Number);
    const mapped = slots.map((slot, index) => {
        const screen = slot.referenceScreen;
        const width = screen?.width || 0,
            height = screen?.height || 0;
        if (!width || !height || !profile) {
            error ||= "参考分屏尺寸缺失，请重新分析";
            return slot;
        }
        const ratio = width / height;
        const candidates = sizes.filter((value) => {
            const [w, h] = dimensions(value);
            return w > 0 && h > 0 && Math.abs(w / h / ratio - 1) <= 0.02;
        });
        let size = candidates.sort((a, b) => {
            const [aw, ah] = dimensions(a),
                [bw, bh] = dimensions(b);
            return Math.abs(aw / ah / ratio - 1) - Math.abs(bw / bh / ratio - 1);
        })[0];
        if (!size && profile.size.allowCustom && profile.size.parameter !== "none") {
            if (profile.size.parameter === "aspect_ratio") {
                const gcd = (a: number, b: number): number => (b === 0 ? a : gcd(b, a % b));
                const d = gcd(Math.round(width), Math.round(height)) || 1;
                size = `${Math.round(width) / d}:${Math.round(height) / d}`;
            } else {
                const edge = Math.max(0, ...sizes.filter((v) => v.includes("x")).flatMap(dimensions)) || (parseFloat(resolution) || 2) * 1024;
                const scale = edge / Math.max(width, height);
                size = `${Math.max(16, Math.round((width * scale) / 16) * 16)}x${Math.max(16, Math.round((height * scale) / 16) * 16)}`;
            }
        }
        if (!size) error ||= `所选模型不支持第 ${index + 1} 屏的参考比例，请更换支持自定义画幅的模型`;
        return { ...slot, ratio: size || slot.ratio };
    });
    return { slots: mapped, error };
}

export function packageReferenceCapacity(config: AiConfig, textModel: string, count: number) {
    if (!textModel) return "电商 Agent 模型配置不可用";
    const maxImages = modelCapabilityConfigFor(config, textModel).text?.references.maxImages || 0;
    return maxImages < count ? `当前 Agent 模型最多读取 ${maxImages} 张图，请减少图片后重试` : "";
}

function detailReferenceImages(draft: EcommerceDraft) {
    return activeCommerceReferences(draft).map((reference) => ({
        id: reference.resourceId,
        name: reference.name || reference.role,
        type: "image/*" as const,
        dataUrl: "" as const,
        storageKey: resourceStorageKey(reference.resourceId),
    }));
}

function detailMentionContext(draft: EcommerceDraft, resourceIds: string[]) {
    const tokens = new Set(draft.instruction.match(detailMentionPattern) || []);
    const mapping = detailPromptReferences(draft)
        .filter((item) => tokens.has(`@${item.label}`))
        .map((item) => ({ label: `@${item.label}`, imageIndex: resourceIds.indexOf(item.resourceId) + 1 }))
        .filter((item) => item.imageIndex > 0);
    return mapping.length ? `\n补充要求中的素材引用对应本次输入图片序号：${JSON.stringify(mapping)}。按每张图片原有的商品图或版式参考角色使用。` : "";
}

export async function submitPackageRecognition(scope: string, id: string, config: AiConfig, source: EcommerceDraft, model: string) {
    source = withoutPackageRecognition(source);
    if (source.imageType === "detail" && source.detailCreationMode === "reference") {
        source = { ...source, count: 0, detailScreenCount: 0, referenceMode: "detail", autoPackage: { slots: [], referenceAnalysisVersion: 1 } };
    }
    const refs = detailReferenceImages(source);
    const problem = packageReferenceCapacity(config, model, refs.length);
    if (problem) throw new Error(problem);
    const prepared = await prepareBackendGenerationTask({
        mode: "text",
        prompt:
            "识别商品图中的商品资料，并按当前自动套餐配置拟定逐张提纲。" +
            detailMentionContext(
                source,
                refs.map((ref) => ref.id),
            ),
        config: { ...config, model },
        streamText: false,
        referenceImages: refs,
        metadata: { source: "ecommerce-agent", stage: "package-recognition", ecommerceDraft: source, ecommerceRecognitionPricingVersion: 1 },
    });
    if (getActiveUserScope() !== scope) throw new Error("账号已切换");
    return createGenerationTask({ ...prepared, clientSubmissionId: id });
}

export function readCurrentPackageRecognition(task: GenerationTask, request: { source: EcommerceDraft; settingsSignature: string }, current: EcommerceDraft) {
    // 新补充要求留给下一步策划，旧提纲由用户确认。商品、图片或版式变化仍使结果失效。
    const { instruction } = request.source;
    if (commerceInputSignature({ ...current, instruction }) !== request.settingsSignature) throw new Error("识别期间素材或参数已变化，请重新识别");
    return { ...readPackageRecognition(task, request.source), instructionChanged: current.instruction !== instruction };
}

export function readPackageRecognition(task: GenerationTask, source: EcommerceDraft) {
    const result = JSON.parse(parseBackendGenerationResult(task).text || "null") as EcommercePackageRecognition | null;
    const reference = source.imageType === "detail" && source.detailCreationMode === "reference";
    const slots = source.autoPackage?.slots || [];
    if (!result?.product || !Array.isArray(result.outline) || (!reference && result.outline.length !== slots.length) || (reference && (!result.outline.length || result.outline.length > PACKAGE_OUTPUT_LIMIT)))
        throw new Error("商品识别结果不完整，请重新识别");
    const product = packageProduct(withoutPackageRecognition(source));
    const generatedFields = packageProductFields.filter((field) => !product[field].trim());
    for (const field of generatedFields) {
        const value = result.product[field];
        product[field] = typeof value === "string" ? value : "";
    }
    if (!packageProductFields.some((field) => product[field].trim())) throw new Error("未识别到商品信息，请更换清晰的商品图后重试");
    product.productRecognition = { resourceIds: source.references.map((ref) => ref.resourceId), generatedFields: generatedFields.filter((field) => Boolean(product[field])) };
    if (typeof result.product.geometryLock === "string" && result.product.geometryLock.trim()) product.geometryLock = result.product.geometryLock.trim();
    if (typeof result.product.printedTexts === "string" && result.product.printedTexts.trim()) product.printedTexts = result.product.printedTexts.trim();
    const outline = (
        reference
            ? result.outline.map((entry): EcommercePackageSlot => {
                  if (!entry.referenceScreen?.width || !entry.referenceScreen.height || !entry.ratio) throw new Error("参考分屏缺少比例，请重新分析");
                  return { kind: "detail", ratio: entry.ratio, referenceScreen: entry.referenceScreen };
              })
            : slots
    ).map((slot, index) => {
        const entry = result.outline[index];
        return {
            ...slot,
            title: typeof entry?.title === "string" ? entry.title : "",
            description: typeof entry?.description === "string" ? entry.description : "",
        };
    });
    return { product, outline, ...(reference ? { referenceTaskId: task.id, referenceSummary: result.referenceSummary } : {}) };
}

export function packageImageParameters(profile: ImageCapabilityConfig, size: string, resolution: string) {
    const parameters = commerceImageParameters(profile, size, resolution);
    if (imageResolutionUsesQuality(profile)) return { ...parameters, quality: imageQualityForTier(profile, resolution.toLowerCase()) || parameters.quality };
    if (!profile.parameters && !profile.resolution.supported && profile.size.parameter === "size" && /^\d+(?:\.\d+)?k$/i.test(resolution)) {
        const tier = profile.quality.values.find((value) => value.toLowerCase() === resolution.toLowerCase());
        if (profile.quality.supported && tier) return { ...parameters, quality: tier };
    }
    return parameters;
}

export function usePackageGenerationQuote(config: AiConfig, draft: EcommerceDraft, enabled: boolean) {
    const profile = modelCapabilityConfigFor(config, draft.imageModel).image;
    const refs = commerceRequiredImageReferenceCount(draft);
    const ratios = new Map<string, number>();
    const slots = draft.autoPackage?.slots || [];
    for (const slot of draft.detailScreenCount === 0 ? slots.slice(0, 1) : slots) ratios.set(slot.ratio, (ratios.get(slot.ratio) || 0) + 1);
    const image = profile
        ? [...ratios].map(([size, count]) => ({
              count,
              request: systemModelQuoteRequest(config, draft.imageModel, "image", {
                  capability: "image",
                  input: { textCount: 1, imageCount: refs, referenceImageCount: refs, videoCount: 0, audioCount: 0, characterCount: 0 },
                  imageSize: size,
                  options: packageImageParameters(profile, size, draft.resolution),
              }),
          }))
        : [];
    return useQuery({
        queryKey: ["shop-package-generation-quote", image],
        queryFn: async ({ signal }) => {
            const quote = (request: ModelQuoteRequest) => quoteModel(request, signal).then((response) => response.quote.amountMicrocredits);
            const amounts = await Promise.all(image.map(({ count, request }) => quote(request!).then((amount) => count * amount)));
            return amounts.reduce((sum, amount) => sum + amount, 0) / 1_000_000;
        },
        enabled: enabled && image.length > 0 && image.every(({ request }) => Boolean(request)),
        staleTime: 30_000,
        retry: false,
    });
}

// The outbox retries with the original request and the same server idempotency key.
export async function submitDetailExecution(scope: string, id: string, config: AiConfig, draft: EcommerceDraft) {
    const pending = await retryStoredDetailRequest(scope, id, true);
    if (pending) return pending;
    const profile = modelCapabilityConfigFor(config, draft.imageModel).image;
    if (!profile) throw new Error("所选图片模型不可用");
    const refs = detailReferenceImages(draft);
    const longDetail = draft.detailScreenCount !== undefined;
    const imageCount = commerceRequiredImageReferenceCount(draft);
    // 分屏裁切图由服务端按每张的版式补入。
    const generationRefs = refs.slice(0, imageCount - Number(longDetail));
    assertCommerceImageReferenceCapacity(imageCount, profile.references.maxImages);
    const problem = packageReferenceCapacity(config, draft.agentModel, refs.length);
    if (problem) throw new Error(problem);
    const logicalModelId = logicalModelIDForConfig({ ...config, model: draft.imageModel });
    if (getActiveUserScope() !== scope) throw new Error("账号已切换，未提交创作");
    const prepared =
        longDetail && !draft.autoPackage?.referenceTaskId
            ? await prepareCommerceReferenceViews(draft, Math.min(PACKAGE_PRODUCT_LIMIT + PACKAGE_REFERENCE_LIMIT, modelCapabilityConfigFor(config, draft.agentModel).text?.references.maxImages || 0))
            : { draft, views: [] };
    if (getActiveUserScope() !== scope) throw new Error("账号已切换，未提交创作");
    const readingPrompt = prepared.views.length
        ? `\n原长图的局部阅读窗映射：${JSON.stringify(prepared.views.map(({ sourceResourceId, top, bottom }, index) => ({ inputImageOrder: refs.length + index + 1, sourceResourceId, top, bottom })))}。这些阅读窗用于查阅原图细节，实际分屏边界须根据原图内容判断。`
        : "";
    const readingReferences = prepared.views.map<(typeof refs)[number]>((view) => ({ id: view.resourceId, name: view.name || "长图局部", type: "image/*", dataUrl: "", storageKey: resourceStorageKey(view.resourceId) }));
    return sendDetailRequest(scope, {
        id,
        progressive: true,
        draft: { ...prepared.draft, execution: undefined, planningTaskId: undefined, directionsTaskId: undefined, creativeDirectionId: undefined, creativeRecommendationId: undefined },
        prompt:
            plannerPrompt(prepared.draft) +
            detailMentionContext(
                draft,
                refs.map((ref) => ref.id),
            ) +
            readingPrompt,
        inputSignature: commerceInputSignature(prepared.draft),
        referenceImages: [...refs, ...readingReferences],
        image: {
            kind: "image",
            model: modelOptionName(draft.imageModel),
            ...(logicalModelId ? { logicalModelId } : { channelId: resolveModelChannel(config, draft.imageModel).id }),
            parameters: packageImageParameters(profile, draft.ratio, draft.resolution),
            references: generationRefs.map(({ id: resourceId }) => ({ resourceId, kind: "image", role: "reference" })),
        },
    });
}
