// 图片写入系统剪贴板失败后的降级：把图片地址写进剪贴板。
// Clipboard API 失败（权限、失焦）时还要试旧接口；两者都失败必须返回 false，不能假装已复制。

export async function copyImageAddressFallback(fallbackUrl: string, writeText: ((text: string) => Promise<void>) | undefined, legacyCopy: (text: string) => boolean | Promise<boolean>): Promise<boolean> {
    if (writeText) {
        try {
            await writeText(fallbackUrl);
            return true;
        } catch {
            // 继续尝试旧接口。
        }
    }
    try {
        return await legacyCopy(fallbackUrl);
    } catch {
        return false;
    }
}
