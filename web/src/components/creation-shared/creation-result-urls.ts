/**
 * 快速创作结果的展示地址。
 *
 * 历史消息里的 resultUrls 只是短期 hint（平台代理地址或旧签名地址），真正的身份是 storageKey。
 * 远端图片使用稳定的资源地址，视频使用按 storageKey 保存的签名地址。
 */

export type CreationResultEntry = { key: string; url: string };

/** 签名已过期的 hint 不再交给 <img>/<video>，否则首帧就是 403 空白。 */
export function usableResultUrl(url: string | undefined, now = Date.now()) {
    if (!url) return "";
    const expires = /[?&]expires=(\d+)/.exec(url);
    return !expires || Number(expires[1]) * 1000 > now ? url : "";
}

export function creationResultEntries({
    storageKeys,
    storedUrls,
    resolvedByKey,
    failedByKey,
    isVideo,
    isRemoteKey,
    imageUrlForKey,
    now = Date.now(),
}: {
    storageKeys: string[];
    storedUrls: string[];
    resolvedByKey: Record<string, string>;
    failedByKey: Record<string, boolean>;
    isVideo: boolean;
    isRemoteKey: (storageKey: string) => boolean;
    imageUrlForKey: (storageKey: string) => string;
    now?: number;
}): { entries: CreationResultEntry[]; resolving: boolean } {
    if (!storageKeys.length) {
        const entries = storedUrls.map((url, index) => ({ key: url || String(index), url: usableResultUrl(url, now) })).filter((entry) => entry.url);
        return { entries, resolving: false };
    }
    let resolving = false;
    const entries = storageKeys.map((storageKey, index) => {
        const remote = isRemoteKey(storageKey);
        if (remote && !isVideo) return { key: storageKey, url: imageUrlForKey(storageKey) };
        const resolved = resolvedByKey[storageKey];
        if (resolved) return { key: storageKey, url: resolved };
        // 远端视频先等签名地址，避免换 src 中断播放。
        if (remote && !failedByKey[storageKey]) {
            resolving = true;
            return { key: storageKey, url: "" };
        }
        return { key: storageKey, url: usableResultUrl(storedUrls[index], now) };
    });
    return { entries: entries.filter((entry) => entry.url), resolving };
}
