import { createHash } from "node:crypto";
import { afterEach, describe, expect, test } from "bun:test";

import { sha256Hex } from "../src/lib/sha256";

const secureCrypto = globalThis.crypto;

afterEach(() => {
    globalThis.crypto = secureCrypto;
});

describe("sha256Hex", () => {
    test("没有 crypto.subtle 时与标准 SHA-256 逐字节一致", async () => {
        globalThis.crypto = {} as Crypto;
        expect(await sha256Hex("abc")).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
        // 0–200 覆盖 55/56/64/119/120 等补位与分块边界。
        for (let length = 0; length <= 200; length += 1) {
            const text = "a".repeat(length);
            expect(await sha256Hex(text)).toBe(createHash("sha256").update(text).digest("hex"));
        }
        const chinese = "materialize:任务\0重试:0".repeat(20);
        expect(await sha256Hex(chinese)).toBe(createHash("sha256").update(chinese).digest("hex"));
    });

    test("安全上下文继续使用 Web Crypto，结果相同", async () => {
        expect(await sha256Hex("abc")).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    });
});
