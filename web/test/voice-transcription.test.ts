import { afterEach, describe, expect, it, vi } from "vitest";

import { fetchVoiceTranscriptionStatus, transcribeVoiceAudio } from "@/services/api/audio";

describe("voice transcription api", () => {
    const originalFetch = globalThis.fetch;

    afterEach(() => {
        globalThis.fetch = originalFetch;
        vi.restoreAllMocks();
    });

    it("returns true when backend reports available=true and false on unavailable/error", async () => {
        globalThis.fetch = vi.fn().mockResolvedValueOnce(
            new Response(JSON.stringify({ code: 0, data: { available: true } }), {
                status: 200,
                headers: { "Content-Type": "application/json" },
            }),
        ) as unknown as typeof fetch;
        expect(await fetchVoiceTranscriptionStatus()).toBe(true);

        globalThis.fetch = vi.fn().mockResolvedValueOnce(
            new Response(JSON.stringify({ code: 0, data: { available: false } }), {
                status: 200,
                headers: { "Content-Type": "application/json" },
            }),
        ) as unknown as typeof fetch;
        expect(await fetchVoiceTranscriptionStatus()).toBe(false);

        globalThis.fetch = vi.fn().mockResolvedValueOnce(new Response("not found", { status: 404 })) as unknown as typeof fetch;
        expect(await fetchVoiceTranscriptionStatus()).toBe(false);
    });

    it("uploads audio multipart payload and parses transcribed text", async () => {
        let capturedUrl = "";
        let capturedForm: FormData | null = null;
        globalThis.fetch = vi.fn().mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
            capturedUrl = String(input);
            capturedForm = init?.body as FormData;
            return new Response(JSON.stringify({ code: 0, data: { text: "  生成一只戴墨镜的猫  ", duration: 1.8, model: "whisper-1" } }), {
                status: 200,
                headers: { "Content-Type": "application/json" },
            });
        }) as unknown as typeof fetch;

        const blob = new Blob(["OggS-audio"], { type: "audio/ogg;codecs=opus" });
        const result = await transcribeVoiceAudio(blob, { language: "zh" });

        expect(capturedUrl).toBe("/api/audio/transcriptions");
        expect(capturedForm).toBeInstanceOf(FormData);
        const uploaded = capturedForm!.get("file") as File;
        expect(uploaded).toBeInstanceOf(File);
        expect(uploaded.name).toBe("voice.ogg");
        expect(capturedForm!.get("language")).toBe("zh");
        expect(result).toEqual({ text: "生成一只戴墨镜的猫", duration: 1.8, model: "whisper-1" });
    });

    it("surfaces backend error message on non-2xx response", async () => {
        globalThis.fetch = vi.fn().mockResolvedValueOnce(
            new Response(JSON.stringify({ code: 503, msg: "语音转文字服务暂未配置" }), {
                status: 503,
                headers: { "Content-Type": "application/json" },
            }),
        ) as unknown as typeof fetch;

        await expect(transcribeVoiceAudio(new Blob(["abc"], { type: "audio/webm" }))).rejects.toThrow("语音转文字服务暂未配置");
    });
});
