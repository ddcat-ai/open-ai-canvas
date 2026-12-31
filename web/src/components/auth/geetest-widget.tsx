import { useEffect, useImperativeHandle, useRef, useState, type Ref } from "react";
import type { GeetestProof } from "@/services/api/captcha";

type GeetestInstance = {
    onReady: (callback: () => void) => GeetestInstance;
    onSuccess: (callback: () => void) => GeetestInstance;
    onFail: (callback: () => void) => GeetestInstance;
    onError: (callback: () => void) => GeetestInstance;
    onClose: (callback: () => void) => GeetestInstance;
    showCaptcha: () => void;
    getValidate: () => GeetestProof | false;
    destroy: () => void;
};
type InitGeetest = (options: Record<string, unknown>, callback: (instance: GeetestInstance) => void) => void;

declare global {
    interface Window {
        initGeetest4?: InitGeetest;
    }
}

export class CaptchaCancelledError extends Error {
    constructor() {
        super("已取消安全验证");
        this.name = "CaptchaCancelledError";
    }
}

export type GeetestHandle = { verify: () => Promise<GeetestProof> };
const SCRIPT_ID = "geetest-v4-api";
const LOAD_TIMEOUT_MS = 10000;
let scriptPromise: Promise<InitGeetest> | null = null;

function loadGeetest(): Promise<InitGeetest> {
    if (window.initGeetest4) return Promise.resolve(window.initGeetest4);
    if (scriptPromise) return scriptPromise;
    scriptPromise = new Promise<InitGeetest>((resolve, reject) => {
        const existing = document.getElementById(SCRIPT_ID) as HTMLScriptElement | null;
        const script = existing || document.createElement("script");
        let settled = false;
        const finish = (error?: Error) => {
            if (settled) return;
            settled = true;
            window.clearTimeout(timeout);
            script.removeEventListener("load", onLoad);
            script.removeEventListener("error", onError);
            if (error) {
                script.remove();
                reject(error);
            } else resolve(window.initGeetest4!);
        };
        const onLoad = () => finish(window.initGeetest4 ? undefined : new Error("安全验证加载失败，请重试"));
        const onError = () => finish(new Error("安全验证加载失败，请检查网络后重试"));
        const timeout = window.setTimeout(() => finish(new Error("安全验证加载超时，请检查网络后重试")), LOAD_TIMEOUT_MS);
        script.addEventListener("load", onLoad, { once: true });
        script.addEventListener("error", onError, { once: true });
        if (!existing) {
            script.id = SCRIPT_ID;
            script.src = "https://static.geetest.com/v4/gt4.js";
            script.async = true;
            document.head.appendChild(script);
        }
    }).finally(() => {
        scriptPromise = null;
    });
    return scriptPromise;
}

const LANGUAGES: Record<string, string> = { zh: "zho", en: "eng", ja: "jpn", ko: "kor", fr: "fra", de: "deu" };

export function GeetestWidget({ captchaId, language, onReadyChange, ref }: { captchaId: string; language: string; onReadyChange: (ready: boolean) => void; ref?: Ref<GeetestHandle> }) {
    const instanceRef = useRef<GeetestInstance | null>(null);
    const readyRef = useRef(false);
    const callbacksRef = useRef(onReadyChange);
    const pendingRef = useRef<{ resolve: (proof: GeetestProof) => void; reject: (error: Error) => void; timeout: number } | null>(null);
    const [ready, setReady] = useState(false);
    const [error, setError] = useState("");
    const [retryKey, setRetryKey] = useState(0);
    callbacksRef.current = onReadyChange;

    const settle = (proof?: GeetestProof, cause?: Error) => {
        const pending = pendingRef.current;
        if (!pending) return;
        pendingRef.current = null;
        window.clearTimeout(pending.timeout);
        if (proof) pending.resolve(proof);
        else pending.reject(cause || new CaptchaCancelledError());
    };

    useImperativeHandle(
        ref,
        () => ({
            verify: () => {
                if (!readyRef.current || !instanceRef.current) return Promise.reject(new Error("安全验证尚未就绪，请稍后重试"));
                if (pendingRef.current) return Promise.reject(new Error("正在进行安全验证，请完成当前验证"));
                return new Promise<GeetestProof>((resolve, reject) => {
                    pendingRef.current = {
                        resolve,
                        reject,
                        timeout: window.setTimeout(() => settle(undefined, new Error("安全验证超时，请重试")), 120000),
                    };
                    try {
                        instanceRef.current!.showCaptcha();
                    } catch {
                        settle(undefined, new Error("安全验证启动失败，请重试"));
                    }
                });
            },
        }),
        [],
    );

    useEffect(() => {
        let disposed = false;
        let instance: GeetestInstance | null = null;
        readyRef.current = false;
        setReady(false);
        callbacksRef.current(false);
        setError("");
        const fail = (message: string) => {
            if (disposed) return;
            readyRef.current = false;
            setReady(false);
            callbacksRef.current(false);
            setError(message);
            settle(undefined, new Error(message));
        };
        const initializationTimeout = window.setTimeout(() => fail("安全验证加载超时，请重新加载"), LOAD_TIMEOUT_MS * 2);
        if (!captchaId) fail("安全验证尚未配置完整，请联系管理员");
        else
            void loadGeetest()
                .then((init) => {
                    if (disposed) return;
                    init({ captchaId, product: "bind", language: LANGUAGES[language.split("-")[0]] || "eng", protocol: "https://", timeout: LOAD_TIMEOUT_MS, onError: () => fail("安全验证加载失败，请重试") }, (captcha) => {
                        if (disposed) {
                            captcha.destroy();
                            return;
                        }
                        instance = captcha;
                        instanceRef.current = captcha;
                        captcha
                            .onReady(() => {
                                if (disposed) return;
                                window.clearTimeout(initializationTimeout);
                                readyRef.current = true;
                                setReady(true);
                                setError("");
                                callbacksRef.current(true);
                            })
                            .onSuccess(() => {
                                if (disposed || !pendingRef.current) return;
                                const result = captcha.getValidate();
                                if (!result || ![result.lot_number, result.captcha_output, result.pass_token, result.gen_time].every((value) => typeof value === "string" && value.length > 0)) {
                                    fail("安全验证结果无效，请重试");
                                    return;
                                }
                                const { lot_number, captcha_output, pass_token, gen_time } = result;
                                settle({ lot_number, captcha_output, pass_token, gen_time });
                            })
                            .onFail(() => {
                                if (!disposed) settle(undefined, new Error("安全验证未通过，请重试"));
                            })
                            .onError(() => fail("安全验证发生错误，请重新加载"))
                            .onClose(() => {
                                if (!disposed) settle();
                            });
                    });
                })
                .catch(() => fail("安全验证加载失败，请检查网络后重试"));
        return () => {
            disposed = true;
            window.clearTimeout(initializationTimeout);
            readyRef.current = false;
            instanceRef.current = null;
            settle();
            instance?.destroy();
        };
    }, [captchaId, language, retryKey]);

    if (ready && !error) return null;
    return (
        <div className="auth-turnstile-status" role="status" aria-live="polite">
            {error || "正在准备安全验证…"}
            {error ? (
                <>
                    {" "}
                    <button type="button" className="auth-form-link" onClick={() => setRetryKey((value) => value + 1)}>
                        重新加载验证
                    </button>
                </>
            ) : null}
        </div>
    );
}
