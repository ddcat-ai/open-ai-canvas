import localforage from "localforage";

export type ReplicationSubmission = { projectId: string; submissionId: string };

// 在付费启动前持久化；写失败就阻止启动，刷新或网络重试继续找回同一项目。
const submissions = localforage.createInstance({ name: "yingce", storeName: "video_replication_submissions" });

export async function loadReplicationSubmission(owner: string) {
    if (!owner) throw new Error("请登录后再生成");
    return submissions.getItem<ReplicationSubmission>(owner);
}

export async function saveReplicationSubmission(owner: string, submission: ReplicationSubmission) {
    if (!owner) throw new Error("请登录后再生成");
    await submissions.setItem(owner, submission);
}

export async function clearReplicationSubmission(owner: string) {
    await submissions.removeItem(owner);
}
