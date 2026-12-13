import { afterEach, expect, test } from "bun:test";
import { mergeTaskHistoryPage } from "@/pages/tasks/task-history";
import { apiClient } from "@/services/api/request";
import { listGenerationTaskPage, listGenerationTasks, type GenerationTask } from "@/services/api/task-center";

const originalAdapter = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
});

const task = (id: string): GenerationTask => ({
    id,
    type: "canvas_video",
    projectId: "board",
    prompt: "",
    attempts: 1,
    status: "succeeded",
    createdAt: "2026-01-01",
    updatedAt: "2026-01-01",
});

test("任务中心轮询最新页后仍能继续翻页，无重复、无回退，过时的下一页响应无效", () => {
    const initial = { tasks: [task("2"), task("1")], nextCursor: "first" };
    const older = mergeTaskHistoryPage(initial, { tasks: [task("0")], nextCursor: "second" }, "first");
    const refreshed = mergeTaskHistoryPage(older, { tasks: [task("3"), task("2")], nextCursor: "moved" });
    expect(refreshed.nextCursor).toBe("second");
    expect(refreshed.tasks.map((item) => item.id)).toEqual(["3", "2", "1", "0"]);
    expect(mergeTaskHistoryPage(refreshed, { tasks: [task("late")] }, "first")).toBe(refreshed);
    const end = mergeTaskHistoryPage(refreshed, { tasks: [task("last")] }, "second");
    expect(end.nextCursor).toBeUndefined();
    expect(mergeTaskHistoryPage(end, { tasks: [task("3"), task("2")], nextCursor: "moved" })).toBe(end);
});

test("首屏请求期间创建任务也能继续加载，并保留服务端列表返回的首个游标", () => {
    const first = mergeTaskHistoryPage({ tasks: [task("new")] }, { tasks: [task("new"), task("previous")], nextCursor: "older" });
    expect(first.nextCursor).toBe("older");
    expect(first.tasks.map((item) => item.id)).toEqual(["new", "previous"]);
});

test("翻页期间迟到的旧轮询不能把已成功的视频改回运行中", () => {
    const completed = { ...task("video"), updatedAt: "2026-01-01T12:01:00Z", previewUrl: "/api/resources/clip/file" };
    const running = { ...task("video"), updatedAt: "2026-01-01T12:00:00Z", status: "running" as const };
    const history = { tasks: [completed, task("older")], nextCursor: "next" };
    expect(mergeTaskHistoryPage(history, { tasks: [running], nextCursor: "out-of-date" })).toBe(history);
});

test("历史查询发送画布和视频筛选条件，不截断 100 条以后的结果", async () => {
    const items = Array.from({ length: 106 }, (_, i) => task(String(i)));
    const requests: Array<Record<string, string>> = [];
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/tasks");
        requests.push(config.params);
        const after = config.params.cursor === "continue" ? 100 : 0;
        return {
            config,
            status: 200,
            statusText: "OK",
            headers: {},
            data: { code: 0, data: { tasks: items.slice(after, after + config.params.pageSize), nextCursor: after ? undefined : "continue" } },
        };
    };
    const result = await listGenerationTasks(106, { projectId: "board" });
    expect(result).toHaveLength(106);
    expect(new Set(result.map((item) => item.id)).size).toBe(106);
    expect(requests[0]).toMatchObject({ pagination: "cursor", projectId: "board", pageSize: 100 });
    expect(requests[1]).toMatchObject({ cursor: "continue", projectId: "board" });
    const page = await listGenerationTaskPage({ cursor: "continue", limit: 100, activeOnly: false, projectId: "board", videoResultsOnly: true });
    expect(page.tasks).toHaveLength(6);
    expect(page.nextCursor).toBeUndefined();
    expect(requests[2]).toMatchObject({ videoResultsOnly: true, projectId: "board", cursor: "continue" });
});
