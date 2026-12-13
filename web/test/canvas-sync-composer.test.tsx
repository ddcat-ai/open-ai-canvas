import { expect, test } from "bun:test";
import { resolve } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentChatComposer } from "../src/components/canvas/canvas-cloud-agent-composer";
import { canvasThemes } from "../src/lib/canvas-theme";

test("unconfirmed sync prevents sending without disabling the real Agent input", () => {
    const markup = renderToStaticMarkup(<AgentChatComposer prompt="Keep this draft" submitDisabled placeholder="Compose" theme={canvasThemes.dark} onPromptChange={() => {}} onSubmit={() => {}} />);
    const sendButton = markup.match(/<button[^>]*aria-label="发送"[^>]*>/)?.[0];
    expect(sendButton).toBeDefined();
    expect(sendButton).toContain("disabled");
    expect(markup).toContain('aria-label="Agent 输入"');
    expect(markup).not.toContain('contenteditable="false"');
});

test("在独立 DOM 中验证同步状态和缺图时的手动保存提示", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-save-status.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("2 pass");
    expect(output).toContain("0 fail");
}, 35000);
