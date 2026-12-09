import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import type { CaptchaProof, PublicCaptchaSetting } from "@/services/api/captcha";
import { TurnstileWidget } from "./turnstile-widget";
import { CaptchaCancelledError, GeetestWidget, type GeetestHandle } from "./geetest-widget";

export { CaptchaCancelledError } from "./geetest-widget";

export type AuthCaptchaController = {
    run: <T>(action: (proof: CaptchaProof) => Promise<T>) => Promise<T>;
    busy: boolean;
    blocked: boolean;
    widget: ReactNode;
};

/** One proof belongs to one request; sending a code and submitting a form cannot share it. */
export function useAuthCaptcha(setting: PublicCaptchaSetting | undefined, scope: string): AuthCaptchaController {
    const { i18n } = useTranslation();
    const language = i18n.resolvedLanguage || i18n.language || "zh-CN";
    const [resetKey, setResetKey] = useState(0);
    const contextKey = `${setting?.provider}:${setting?.siteKey}:${setting?.captchaId}:${language}:${scope}`;
    const key = `${contextKey}:${resetKey}`;
    const contextRef = useRef(contextKey);
    contextRef.current = contextKey;
    const keyRef = useRef(key);
    keyRef.current = key;
    const geetest = useRef<GeetestHandle>(null);
    const mounted = useRef(false);
    const inFlight = useRef(false);
    const focusRestore = useRef<{ trigger: HTMLElement; contextKey: string } | null>(null);
    const [busy, setBusy] = useState(false);
    const [token, setToken] = useState({ key: "", value: "" });
    const [ready, setReady] = useState({ key: "", value: false });
    useEffect(() => {
        mounted.current = true;
        return () => {
            mounted.current = false;
        };
    }, []);

    const run = useCallback(
        async <T,>(action: (proof: CaptchaProof) => Promise<T>): Promise<T> => {
            if (inFlight.current) throw new CaptchaCancelledError();
            const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
            focusRestore.current = null;
            let failed = false;
            inFlight.current = true;
            setBusy(true);
            try {
                let proof: CaptchaProof = {};
                if (setting?.provider === "turnstile") {
                    if (!setting.siteKey || token.key !== key || !token.value) throw new Error("请完成安全验证");
                    proof = { turnstileToken: token.value };
                } else if (setting?.provider === "geetest") {
                    if (!geetest.current) throw new Error("安全验证尚未就绪，请稍后重试");
                    proof = { geetest: await geetest.current.verify() };
                }
                if (!mounted.current || keyRef.current !== key) throw new CaptchaCancelledError();
                return await action(proof);
            } catch (error) {
                failed = true;
                throw error;
            } finally {
                inFlight.current = false;
                if (mounted.current) {
                    setBusy(false);
                    setToken({ key: "", value: "" });
                    if (setting?.provider && setting.provider !== "none") setResetKey((value) => value + 1);
                    if (failed && trigger) focusRestore.current = { trigger, contextKey };
                }
            }
        },
        [contextKey, key, setting?.provider, setting?.siteKey, token],
    );

    const blocked = setting?.provider === "turnstile" ? token.key !== key || !token.value : setting?.provider === "geetest" ? ready.key !== key || !ready.value : false;
    useEffect(() => {
        const pending = focusRestore.current;
        if (!pending) return;
        if (pending.contextKey !== contextKey || !pending.trigger.isConnected) {
            focusRestore.current = null;
            return;
        }
        if (busy || blocked) return;
        const frame = window.requestAnimationFrame(() => {
            if (focusRestore.current !== pending || !mounted.current || contextRef.current !== pending.contextKey) return;
            const active = document.activeElement;
            // The new challenge and the form must both finish enabling the trigger before focus is restored.
            if (pending.trigger.isConnected && !pending.trigger.matches(":disabled") && (active === document.body || active === pending.trigger || !active?.isConnected)) {
                pending.trigger.focus();
                focusRestore.current = null;
            } else if (!pending.trigger.isConnected || (active !== document.body && active !== pending.trigger && active?.isConnected)) focusRestore.current = null;
        });
        return () => window.cancelAnimationFrame(frame);
    });
    const widget =
        setting?.provider === "turnstile" ? (
            <TurnstileWidget key={key} siteKey={setting.siteKey || ""} onToken={(value) => setToken({ key, value })} />
        ) : setting?.provider === "geetest" ? (
            <GeetestWidget key={key} ref={geetest} captchaId={setting.captchaId || ""} language={language} onReadyChange={(value) => setReady({ key, value })} />
        ) : null;
    return { run, busy, blocked, widget };
}
