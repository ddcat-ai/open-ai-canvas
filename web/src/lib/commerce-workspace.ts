/** 工作区归属是内容上下文，不替代服务端账号鉴权。 */
export function commerceDraftKey(scope: string, workspace: string) {
    if (workspace === "image") return scope;
    if (workspace.startsWith("canvas:")) return JSON.stringify([scope, "canvas", workspace.slice(7)]);
    return JSON.stringify([scope, "shop", workspace]);
}

export function imageWorkspace(record: { workspace?: string; canvasProjectId?: string }) {
    return record.canvasProjectId ? `canvas:${record.canvasProjectId}` : record.workspace || "image";
}

export function videoWorkspace(project: { workspace?: string; parameters?: { workspace?: string; viral?: unknown; viralSource?: string } }) {
    return project.workspace || project.parameters?.workspace || (project.parameters?.viral || project.parameters?.viralSource ? "script" : "video");
}
