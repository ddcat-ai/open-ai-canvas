export function isMissingVideoResult(error?: string) {
    return /声明式协议已完成但没有返回(?:结果|媒体地址)|任务成功但(?:没有|未)返回视频 URL/i.test(error || "");
}

export function creationMessageMayHaveExternalVideoResult(message: { mode?: string; status?: string; errorKind?: string; error?: string }) {
    return message.mode === "video" && message.status === "error" && message.errorKind === "task" && isMissingVideoResult(message.error);
}
