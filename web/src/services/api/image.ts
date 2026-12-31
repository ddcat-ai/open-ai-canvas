import { resolveModelRequestConfig, type AiConfig } from "@/stores/use-config-store";
import { dataUrlToFile } from "@/lib/image-utils";
import { buildImageReferencePromptText } from "@/lib/image-reference-prompt";
import { imageToDataUrl } from "@/services/image-storage";
import type { ReferenceImage } from "@/types/image";
import { withOpenAIPromptCacheKey } from "@/lib/openai-prompt-cache";
import { imageResponseFormatFor, modelCapabilityConfigFor, normalizeImageValue } from "@/lib/model-capabilities";
import { assertMediaSettings, resolvedMediaConfig } from "@/lib/media-settings";
import { buildGeminiImageGenerationConfig, parseGeminiImageDataUrl } from "@/lib/gemini-image";
import { isVolcengineArkImageProtocol } from "@/lib/model-protocols";
import { aiApiUrl, aiHeaders, geminiBaseUrl, imageChannelTransport, postChannelJSON, postGeminiJSON, postVolcengineArkImage } from "@/services/api/image-transport";

const IMAGE_OUTPUT_FORMAT = "png";
import type { AiTextMessage, GeminiInteractionPayload, ImageApiResponse, RequestOptions, ResponseApiPayload, ResponseFunctionTool, ResponseInputMessage, ToolChoice, ToolResponseResult } from "@/services/api/image-contracts";
import { normalizeGrokImageResolution, normalizeQuality, normalizeVolcengineArkImageSize, resolveImageRequestSize, validateImageCapability } from "@/services/api/image-validation";
import { parseGeminiImagePayload, parseGeminiInteractionImages, parseImagePayload, readAxiosError } from "@/services/api/image-response";
import { toChatCompletionMessages, toChatCompletionToolChoice, toClaudeBody, toGeminiBody, toGeminiToolOptions, toResponseInput, toResponseTool, withSystemMessage } from "@/services/api/image-protocols";
import { requestGeminiStreamingResponse, requestStreamingChatCompletion, requestStreamingClaude, requestStreamingResponse } from "@/services/api/image-streaming";
import { resolveTextWire } from "@/services/api/text-wire";
export { buildBackendToolRequests } from "@/services/api/image-protocols";
export type { AiTextContentPart, AiTextMessage, ResponseFunctionTool, ResponseInputMessage, ResponseToolCall, ToolChoice, ToolResponseResult } from "@/services/api/image-contracts";

function withSystemPrompt(config: AiConfig, prompt: string) {
    const systemPrompt = config.systemPrompt.trim();
    return systemPrompt ? `${systemPrompt}\n\n${prompt}` : prompt;
}

function isToolChoiceCompatibilityError(error: unknown) {
    const message = error instanceof Error ? error.message : "";
    return /tool[_\s-]?choice|thinking\s+mode/i.test(message);
}

async function requestGeminiImages(config: AiConfig, prompt: string, references: ReferenceImage[], image: ReturnType<typeof normalizeImageValue>, interactions: boolean, options?: RequestOptions) {
    // 参考图先完整读取并校验一次，再复用已解析的 inlineData；不能让每个输出重新读取 storageKey，
    // 否则资源缓存瞬时未命中时会出现“偶发缺参考图”或把 storageKey 当 URL 请求的问题。
    const referenceParts = await Promise.all(
        references.map(async (image) => {
            const dataUrl = await imageToDataUrl(image);
            const inlineData = parseGeminiImageDataUrl(dataUrl);
            return { inlineData };
        }),
    );
    const generationConfig = buildGeminiImageGenerationConfig(image.size, image.quality, extractThinkingLevel(config), image.imageResolution);
    const count = Number(image.count);
    if (interactions) {
        const url = geminiBaseUrl(config).replace(/\/v1$/i, "/v1beta") + "/interactions";
        const thinking = generationConfig.thinkingConfig?.thinkingLevel;
        const body = {
            model: config.model,
            input: [...referenceParts.map(({ inlineData }) => ({ type: "image", mime_type: inlineData.mimeType, data: inlineData.data })), { type: "text", text: prompt }],
            system_instruction: config.systemPrompt.trim() || undefined,
            generation_config: thinking ? { thinking_level: thinking.toLowerCase() } : undefined,
            response_format: { type: "image", mime_type: "image/png", aspect_ratio: generationConfig.imageConfig?.aspectRatio, image_size: generationConfig.imageConfig?.imageSize },
        };
        const requests = Array.from({ length: count }, () => postChannelJSON<GeminiInteractionPayload>(config, url, body, options).then(parseGeminiInteractionImages));
        return (await Promise.all(requests)).flat();
    }
    const body = {
        ...toGeminiBody(config, [{ role: "user", content: prompt }], { generationConfig }),
        contents: [{ role: "user", parts: [{ text: prompt }, ...referenceParts] }],
    };
    const requests = Array.from({ length: count }, () => postGeminiJSON(config, body, options).then(parseGeminiImagePayload));
    return (await Promise.all(requests)).flat();
}

function extractThinkingLevel(config: AiConfig): string | undefined {
    try {
        const parsed = JSON.parse(config.imageParameters || "{}");
        if (typeof parsed.thinkingLevel === "string") return parsed.thinkingLevel;
        if (typeof parsed.thinking_level === "string") return parsed.thinking_level;
    } catch {}
    const record: Record<string, unknown> = { ...config };
    return typeof record.thinkingLevel === "string" ? record.thinkingLevel : undefined;
}

export async function requestGeneration(config: AiConfig, prompt: string, options?: RequestOptions) {
    const selectedModel = config.model || config.imageModel;
    assertMediaSettings(config, "image", selectedModel);
    config = resolvedMediaConfig(config, "image", selectedModel);
    const requestConfig = resolveModelRequestConfig(config, selectedModel);
    const imageProfile = modelCapabilityConfigFor(config, selectedModel).image!;
    validateImageCapability(imageProfile, []);
    const normalizedImage = normalizeImageValue(imageProfile, config, requestConfig.interfaceType);
    const n = Number(normalizedImage.count);
    if (requestConfig.interfaceType === "gemini-image") {
        try {
            return await requestGeminiImages(requestConfig, prompt, [], normalizedImage, imageProfile.interactions?.supported === true, options);
        } catch (error) {
            throw new Error(readAxiosError(error, "请求失败"));
        }
    }
    if (requestConfig.interfaceType === "grok-image") {
        try {
            const size = normalizedImage.size && normalizedImage.size !== "auto" ? normalizedImage.size : undefined;
            const aspectRatio = size?.includes(":") ? size : undefined;
            const resolution = normalizeGrokImageResolution(normalizedImage.imageResolution !== "auto" ? normalizedImage.imageResolution : normalizedImage.quality);
            const responseData = await postChannelJSON<ImageApiResponse>(
                requestConfig,
                aiApiUrl(requestConfig, "/images/generations"),
                {
                    model: requestConfig.model,
                    prompt: withSystemPrompt(requestConfig, prompt),
                    n,
                    response_format: "url",
                    ...(size ? { size } : {}),
                    ...(aspectRatio ? { aspect_ratio: aspectRatio } : {}),
                    ...(resolution ? { resolution } : {}),
                },
                options,
            );
            return parseImagePayload(responseData);
        } catch (error) {
            throw new Error(readAxiosError(error, "Grok 图片生成失败"));
        }
    }
    const quality = imageProfile.quality.supported && normalizedImage.quality !== "auto" ? normalizeQuality(normalizedImage.quality) || normalizedImage.quality : undefined;
    const requestSize = resolveImageRequestSize(imageProfile, imageProfile.resolution.supported ? normalizedImage.imageResolution : quality, normalizedImage.size);
    const responseFormat = imageResponseFormatFor(imageProfile);
    const isVolcengineArk = isVolcengineArkImageProtocol(requestConfig.interfaceType);
    const normalizedRequestSize = requestSize?.parameter === "size" && isVolcengineArk ? { ...requestSize, value: normalizeVolcengineArkImageSize(requestSize.value)! } : requestSize;
    try {
        const payload = isVolcengineArk
            ? {
                  model: requestConfig.model,
                  prompt: withSystemPrompt(requestConfig, prompt),
                  n,
                  response_format: "b64_json",
                  watermark: false,
                  ...(normalizedRequestSize ? { [normalizedRequestSize.parameter]: normalizedRequestSize.value } : {}),
              }
            : {
                  model: requestConfig.model,
                  prompt: withSystemPrompt(requestConfig, prompt),
                  n,
                  ...(quality ? { quality } : {}),
                  ...(requestSize ? { [requestSize.parameter]: requestSize.value } : {}),
                  ...(responseFormat ? { response_format: responseFormat } : {}),
                  ...(imageProfile.outputFormat.supported ? { output_format: IMAGE_OUTPUT_FORMAT } : {}),
                  ...(imageProfile.transparentBackground.supported && normalizedImage.transparentBackground === "true" ? { background: "transparent" } : {}),
              };
        const responseData = isVolcengineArk ? await postVolcengineArkImage(requestConfig, payload, options) : await postChannelJSON<ImageApiResponse>(requestConfig, aiApiUrl(requestConfig, "/images/generations"), payload, options);
        const images = parseImagePayload(responseData);
        return images;
    } catch (error) {
        throw new Error(readAxiosError(error, "请求失败"));
    }
}

async function grokImageInputURL(image: ReferenceImage) {
    const candidate = image.url?.trim() || "";
    if (/^https?:\/\//i.test(candidate)) return candidate;
    return imageToDataUrl(image);
}

export async function requestEdit(config: AiConfig, prompt: string, references: ReferenceImage[], mask?: ReferenceImage, options?: RequestOptions) {
    const selectedModel = config.model || config.imageModel;
    assertMediaSettings(config, "image", selectedModel);
    config = resolvedMediaConfig(config, "image", selectedModel);
    const requestConfig = resolveModelRequestConfig(config, selectedModel);
    const imageProfile = modelCapabilityConfigFor(config, selectedModel).image!;
    validateImageCapability(imageProfile, references, mask);
    const normalizedImage = normalizeImageValue(imageProfile, config, requestConfig.interfaceType);
    const n = Number(normalizedImage.count);
    const requestPrompt = buildImageReferencePromptText(prompt, references);
    if (requestConfig.interfaceType === "gemini-image") {
        if (mask) throw new Error("Gemini 调用格式暂不支持蒙版编辑");
        try {
            return await requestGeminiImages(requestConfig, requestPrompt, references, normalizedImage, imageProfile.interactions?.supported === true, options);
        } catch (error) {
            throw new Error(readAxiosError(error, "请求失败"));
        }
    }
    if (requestConfig.interfaceType === "grok-image") {
        if (mask) throw new Error("Grok 图片协议不支持蒙版编辑，请移除蒙版后重试");
        if (references.length !== 1) throw new Error("Grok 图片编辑必须提供且仅支持 1 张参考图");
        try {
            const imageUrl = await grokImageInputURL(references[0]);
            const size = normalizedImage.size && normalizedImage.size !== "auto" ? normalizedImage.size : undefined;
            const aspectRatio = size?.includes(":") ? size : undefined;
            const resolution = normalizeGrokImageResolution(normalizedImage.imageResolution !== "auto" ? normalizedImage.imageResolution : normalizedImage.quality);
            const response = await postChannelJSON<ImageApiResponse>(
                requestConfig,
                aiApiUrl(requestConfig, "/images/edits"),
                {
                    model: requestConfig.model,
                    prompt: withSystemPrompt(requestConfig, requestPrompt),
                    image: { url: imageUrl },
                    n,
                    response_format: "url",
                    ...(size ? { size } : {}),
                    ...(aspectRatio ? { aspect_ratio: aspectRatio } : {}),
                    ...(resolution ? { resolution } : {}),
                },
                options,
            );
            return parseImagePayload(response);
        } catch (error) {
            throw new Error(readAxiosError(error, "Grok 图片编辑失败"));
        }
    }
    if (isVolcengineArkImageProtocol(requestConfig.interfaceType)) {
        if (mask) throw new Error("火山方舟图片协议不支持蒙版编辑，请移除蒙版后重试");
        const quality = imageProfile.quality.supported && normalizedImage.quality !== "auto" ? normalizeQuality(normalizedImage.quality) || normalizedImage.quality : undefined;
        const sizeRequest = resolveImageRequestSize(imageProfile, imageProfile.resolution.supported ? normalizedImage.imageResolution : quality, normalizedImage.size);
        const requestSize = sizeRequest?.parameter === "size" ? { ...sizeRequest, value: normalizeVolcengineArkImageSize(sizeRequest.value)! } : sizeRequest;
        try {
            const images = await Promise.all(references.map((image) => imageToDataUrl(image)));
            const response = await postVolcengineArkImage(
                requestConfig,
                {
                    model: requestConfig.model,
                    prompt: withSystemPrompt(requestConfig, requestPrompt),
                    n,
                    response_format: "b64_json",
                    watermark: false,
                    ...(requestSize ? { [requestSize.parameter]: requestSize.value } : {}),
                    ...(images.length === 1 ? { image: images[0] } : images.length > 1 ? { image: images } : {}),
                },
                options,
            );
            return parseImagePayload(response);
        } catch (error) {
            throw new Error(readAxiosError(error, "火山方舟图片生成失败"));
        }
    }
    const quality = imageProfile.quality.supported && normalizedImage.quality !== "auto" ? normalizeQuality(normalizedImage.quality) || normalizedImage.quality : undefined;
    const requestSize = resolveImageRequestSize(imageProfile, imageProfile.resolution.supported ? normalizedImage.imageResolution : quality, normalizedImage.size);
    const formData = new FormData();
    formData.set("model", requestConfig.model);
    formData.set("prompt", withSystemPrompt(requestConfig, requestPrompt));
    formData.set("n", String(n));
    const responseFormat = imageResponseFormatFor(imageProfile);
    if (responseFormat) formData.set("response_format", responseFormat);
    if (imageProfile.outputFormat.supported) formData.set("output_format", IMAGE_OUTPUT_FORMAT);
    if (imageProfile.transparentBackground.supported && normalizedImage.transparentBackground === "true") {
        formData.set("background", "transparent");
    }
    if (quality) {
        formData.set("quality", quality);
    }
    if (requestSize) {
        formData.set(requestSize.parameter, requestSize.value);
    }
    const files = await Promise.all(references.map(async (image) => dataUrlToFile({ ...image, dataUrl: await imageToDataUrl(image) })));
    files.forEach((file) => formData.append("image", file));
    if (mask) formData.set("mask", dataUrlToFile(mask));

    try {
        const images = parseImagePayload(await imageChannelTransport(requestConfig).postForm<ImageApiResponse>(aiApiUrl(requestConfig, "/images/edits"), formData, { signal: options?.signal, headers: aiHeaders(requestConfig) }));
        return images;
    } catch (error) {
        throw new Error(readAxiosError(error, "请求失败"));
    }
}

// 文本请求路径按协议的请求格式选择，而不是比较协议 ID：deepseek-chat 等插件声明的是
// Chat Completions，也要走 /chat/completions。格式未知且协议为空时沿用 Chat Completions，
// 其他未知协议沿用 Responses。
async function textRequestRoute(requestConfig: ReturnType<typeof resolveModelRequestConfig>) {
    const wire = await resolveTextWire(requestConfig);
    if (wire === "claude-api") return "claude" as const;
    if (wire === "chat-completion" || (!wire && !requestConfig.interfaceType)) return "chat" as const;
    return "responses" as const;
}

export async function requestImageQuestion(config: AiConfig, messages: AiTextMessage[], onDelta: (text: string) => void, options?: RequestOptions) {
    const requestConfig = resolveModelRequestConfig(config, config.model || config.textModel);
    try {
        if (requestConfig.apiFormat === "gemini") {
            const answer = (await requestGeminiStreamingResponse(requestConfig, toGeminiBody(requestConfig, messages), onDelta, options)).content || "没有返回内容";
            if (answer === "没有返回内容") onDelta(answer);
            return answer;
        }
        const route = await textRequestRoute(requestConfig);
        if (route === "claude") {
            const answer = (await requestStreamingClaude(requestConfig, toClaudeBody(requestConfig, messages), onDelta, options)).content || "没有返回内容";
            if (answer === "没有返回内容") onDelta(answer);
            return answer;
        }
        if (route === "chat") {
            const answer =
                (
                    await requestStreamingChatCompletion(
                        requestConfig,
                        {
                            model: requestConfig.model,
                            messages: toChatCompletionMessages(withSystemMessage(requestConfig, messages)),
                        },
                        onDelta,
                        options,
                    )
                ).content || "没有返回内容";
            if (answer === "没有返回内容") onDelta(answer);
            return answer;
        }
        const answer =
            (
                await requestStreamingResponse(
                    requestConfig,
                    {
                        model: requestConfig.model,
                        input: toResponseInput(withSystemMessage(requestConfig, messages)),
                    },
                    onDelta,
                    options,
                )
            ).content || "没有返回内容";
        if (answer === "没有返回内容") onDelta(answer);
        return answer;
    } catch (error) {
        throw new Error(readAxiosError(error, "请求失败"));
    }
}

export async function requestToolResponse(config: AiConfig, messages: ResponseInputMessage[], tools: ResponseFunctionTool[], toolChoice: ToolChoice = "auto", onDelta?: (text: string) => void, options?: RequestOptions): Promise<ToolResponseResult> {
    const requestConfig = resolveModelRequestConfig(config, config.model || config.textModel);
    try {
        if (requestConfig.apiFormat === "gemini") {
            return await requestGeminiStreamingResponse(requestConfig, toGeminiBody(requestConfig, messages, toGeminiToolOptions(tools, toolChoice)), onDelta, options);
        }
        const route = await textRequestRoute(requestConfig);
        if (route === "claude") return await requestStreamingClaude(requestConfig, toClaudeBody(requestConfig, messages, tools), onDelta, options);
        if (route === "chat") {
            const chatPayload: Record<string, unknown> = {
                model: requestConfig.model,
                messages: toChatCompletionMessages(withSystemMessage(requestConfig, messages)),
                tools,
                tool_choice: toChatCompletionToolChoice(toolChoice),
                parallel_tool_calls: false,
            };
            try {
                return await requestStreamingChatCompletion(requestConfig, chatPayload, onDelta, options);
            } catch (error) {
                if (!isToolChoiceCompatibilityError(error)) throw error;

                // 部分 OpenAI 兼容上游仅支持 auto，思考模式则可能要求完全省略该字段。
                if (toolChoice !== "auto") {
                    try {
                        return await requestStreamingChatCompletion(requestConfig, { ...chatPayload, tool_choice: toChatCompletionToolChoice("auto") }, onDelta, options);
                    } catch (autoError) {
                        if (!isToolChoiceCompatibilityError(autoError)) throw autoError;
                    }
                }
                const { tool_choice: _ignored, ...withoutToolChoice } = chatPayload;
                void _ignored;
                return await requestStreamingChatCompletion(requestConfig, withoutToolChoice, onDelta, options);
            }
        }
        return await requestStreamingResponse(
            requestConfig,
            withOpenAIPromptCacheKey(
                {
                    model: requestConfig.model,
                    input: toResponseInput(withSystemMessage(requestConfig, messages)),
                    tools: tools.map(toResponseTool),
                    tool_choice: toolChoice,
                    parallel_tool_calls: false,
                },
                options?.promptCacheKey,
            ),
            onDelta,
            options,
        );
    } catch (error) {
        throw new Error(readAxiosError(error, "请求失败"));
    }
}

export { fetchChannelModels, fetchImageModels } from "@/services/api/image-models";
export type { ChannelModelFetchResult } from "@/services/api/image-models";
