/** 保留与后端一致的 SHA-256 格式；局域网 HTTP 页面没有 Web Crypto。 */
export async function sha256Hex(text: string): Promise<string> {
    const bytes = new TextEncoder().encode(text);
    const subtle = globalThis.crypto?.subtle;
    const digest = subtle ? new Uint8Array(await subtle.digest("SHA-256", bytes)) : (await import("@noble/hashes/sha2")).sha256(bytes);
    return Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
}
