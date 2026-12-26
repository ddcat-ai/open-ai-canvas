import { afterAll, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// Isolate transport without module mocks leaking to unrelated API tests.
const dir = mkdtempSync(join(tmpdir(), "memory-proposal-api-"));
const requestPath = join(dir, "request.ts");
writeFileSync(
    requestPath,
    `export const calls = []; export const http = {
    get: async (...args) => { calls.push(["get", ...args]); return {}; },
    post: async (...args) => { calls.push(["post", ...args]); return {}; }
};`,
);
writeFileSync(join(dir, "memories.ts"), readFileSync(new URL("../src/services/api/agent-memories.ts", import.meta.url), "utf8").replace('"./request"', JSON.stringify(requestPath)));
const api: typeof import("../src/services/api/agent-memories") = await import(join(dir, "memories.ts"));
const transport = await import(requestPath);
afterAll(() => rmSync(dir, { recursive: true, force: true }));

test("memory export keeps its dedicated endpoint and long timeout", async () => {
    transport.calls.length = 0;
    await api.exportAgentMemories();
    expect(transport.calls).toEqual([["get", "/agent/memories/export", { timeout: 30_000 }]]);
});
