export async function loadOrStoreGenerationArtifact<TArtifact>(dependencies: {
    effectKey: string;
    read: (effectKey: string) => Promise<TArtifact | null>;
    materialize: () => Promise<TArtifact>;
    write: (effectKey: string, artifact: TArtifact) => Promise<void>;
}): Promise<TArtifact> {
    const existing = await dependencies.read(dependencies.effectKey);
    if (existing) return existing;
    const materialized = await dependencies.materialize();
    await dependencies.write(dependencies.effectKey, materialized);
    return (await dependencies.read(dependencies.effectKey)) ?? materialized;
}

export function generationArtifactStorageKey(effectKey: string, mediaType: "image" | "video" | "audio", scope = "local"): string {
    return `generation-${mediaType}:${scope}:${encodeURIComponent(effectKey)}`;
}

// 旧缓存可能存了回退到应用首页的 HTTP 200 响应，不能当成成片继续上传。
export function isUsableGenerationMedia(blob: Blob | null): blob is Blob {
    return !!blob?.size && !/^(text\/|application\/json)/i.test(blob.type);
}
