import { App } from "antd";
import { useEffect, useRef, useState } from "react";
import { createClientUUID } from "@/lib/client-id";
import { getActiveUserScope } from "@/lib/user-scope";
import { uploadResourceFile } from "@/services/api/resources";
import {
    addVideoReplicationAsset,
    cancelVideoReplication,
    createVideoReplicationProject,
    deleteVideoReplicationAsset,
    deleteVideoReplicationProject,
    getVideoReplicationConfig,
    generateVideoReplication,
    getVideoReplicationProject,
    importVideoReplicationLinkStream,
    listVideoReplicationProjects,
    type VideoReplicationAssetCategory,
    type VideoReplicationProject,
    type VideoReplicationProjectSummary,
    type VideoReplicationPublicConfig,
} from "@/services/api/video-replication";
import { analyzeViral, generateViral, previewViral, saveViralDraft, type ViralDraftPatch } from "@/services/api/viral-video";

const active = (project: VideoReplicationProject | null) => Boolean(project && ["analyzing", "generating", "composing"].includes(project.status));

export function useViralVideo(userId: string) {
    const { message } = App.useApp();
    const [project, setProject] = useState<VideoReplicationProject | null>(null);
    const [projects, setProjects] = useState<VideoReplicationProjectSummary[]>([]);
    const [loading, setLoading] = useState(true);
    const [busy, setBusy] = useState("");
    const [error, setError] = useState("");
    const [publicConfig, setPublicConfig] = useState<VideoReplicationPublicConfig | null>(null);
    const alive = useRef(false);
    const scope = useRef(getActiveUserScope());
    const current = useRef(project);
    const locked = useRef(false);
    const selection = useRef(0);
    current.current = project;
    const storageKey = `yingce:viral-project:user:${userId}`;
    const isCurrent = () => alive.current && scope.current === getActiveUserScope();
    const check = () => {
        if (!isCurrent()) throw new Error("账号已变化，请刷新后重试");
    };
    const accept = (value: VideoReplicationProject) => {
        check();
        current.current = value;
        setProject(value);
        setProjects((items) => [value, ...items.filter((item) => item.id !== value.id)]);
        try {
            localStorage.setItem(storageKey, value.id);
        } catch {
            /* Remote draft remains available in history. */
        }
        return value;
    };
    const refreshList = async () => {
        const items = await listVideoReplicationProjects();
        check();
        setProjects(items.filter((item) => item.videoType === "viral"));
        return items;
    };
    async function run<T>(label: string, operation: () => Promise<T>): Promise<T | undefined> {
        if (locked.current || !isCurrent()) return;
        locked.current = true;
        setBusy(label);
        setError("");
        try {
            return await operation();
        } catch (cause) {
            if (isCurrent()) {
                const text = cause instanceof Error ? cause.message : "操作未完成，请重试";
                setError(text);
                message.error(text);
            }
        } finally {
            locked.current = false;
            if (isCurrent()) setBusy("");
        }
    }
    useEffect(() => {
        alive.current = true;
        const initialSelection = selection.current;
        const controller = new AbortController();
        void Promise.all([listVideoReplicationProjects(controller.signal), getVideoReplicationConfig(controller.signal)])
            .then(async ([items, settings]) => {
                if (!isCurrent()) return;
                setProjects(items.filter((item) => item.videoType === "viral"));
                setPublicConfig(settings);
                let id = "";
                try {
                    id = localStorage.getItem(storageKey) || "";
                } catch {
                    /* History still works without storage. */
                }
                if (id && items.some((item) => item.id === id && item.videoType === "viral")) {
                    const saved = await getVideoReplicationProject(id, controller.signal);
                    if (isCurrent() && selection.current === initialSelection) accept(saved);
                }
            })
            .catch((cause) => {
                if (isCurrent() && !controller.signal.aborted) setError(cause instanceof Error ? cause.message : "历史策划读取失败");
            })
            .finally(() => {
                if (isCurrent()) setLoading(false);
            });
        return () => {
            alive.current = false;
            controller.abort();
        };
    }, [userId]);
    useEffect(() => {
        if (!project || !active(project)) return;
        const id = project.id;
        const controller = new AbortController();
        let pending = false;
        const timer = window.setInterval(() => {
            if (pending || !isCurrent()) return;
            pending = true;
            void getVideoReplicationProject(id, controller.signal)
                .then((value) => {
                    if (isCurrent() && current.current?.id === id) accept(value);
                })
                .catch((cause) => {
                    if (isCurrent() && !controller.signal.aborted) setError(cause instanceof Error ? cause.message : "读取任务状态失败");
                })
                .finally(() => {
                    pending = false;
                });
        }, 3500);
        return () => {
            controller.abort();
            window.clearInterval(timer);
        };
    }, [project?.id, project?.status]);
    async function ensureProject() {
        check();
        if (current.current) return current.current;
        return accept(await createVideoReplicationProject({ title: "我的爆款策划", videoType: "viral" }));
    }
    return {
        project,
        projects,
        loading,
        busy,
        error,
        publicConfig,
        run,
        isCurrent,
        working: active(project),
        newProject() {
            if (locked.current) return;
            current.current = null;
            selection.current++;
            setProject(null);
            setError("");
            try {
                localStorage.removeItem(storageKey);
            } catch {
                /* Optional preference. */
            }
        },
        openProject(id: string) {
            return run("读取历史策划", async () => {
                selection.current++;
                return accept(await getVideoReplicationProject(id));
            });
        },
        async upload(files: FileList | File[], category: VideoReplicationAssetCategory) {
            return run("上传素材", async () => {
                let value = await ensureProject();
                const kind = category === "reference_video" ? "video" : category === "voice_audio" ? "audio" : "image";
                for (const file of Array.from(files)) {
                    check();
                    const resource = await uploadResourceFile(file, kind, { fileName: file.name, idempotencyKey: createClientUUID() });
                    check();
                    value = accept(await addVideoReplicationAsset(value.id, { category, resourceId: resource.id, name: file.name }));
                }
                return value;
            });
        },
        addResource(category: VideoReplicationAssetCategory, resourceId: string, name: string) {
            return run("加入素材", async () => {
                const value = await ensureProject();
                check();
                return accept(await addVideoReplicationAsset(value.id, { category, resourceId, name }));
            });
        },
        importLink(url: string) {
            return run("解析参考视频", async () => {
                const value = await ensureProject();
                check();
                const result = await importVideoReplicationLinkStream(value.id, url, (progress) => {
                    if (isCurrent()) setBusy(progress.message || "正在解析参考视频");
                });
                return accept(result.project);
            });
        },
        removeAsset(id: string) {
            return run("移除素材", async () => {
                const value = current.current;
                if (value) return accept(await deleteVideoReplicationAsset(value.id, id));
            });
        },
        save(patch: Omit<ViralDraftPatch, "revision"> & { revision?: number }, onSaved?: (value: VideoReplicationProject) => void) {
            return run("保存策划", async () => {
                const value = await ensureProject();
                check();
                const saved = await saveViralDraft(value.id, { ...patch, revision: patch.revision ?? value.storyboardRevision });
                check();
                onSaved?.(saved);
                return accept(saved);
            });
        },
        analyze(stage: "recognize" | "script") {
            return run(stage === "recognize" ? "开始识别商品" : "开始创作剧本", async () => {
                const value = await ensureProject();
                check();
                return accept(await analyzeViral(value.id, value.storyboardRevision, stage, createClientUUID()));
            });
        },
        preview() {
            return run("检查生成方案", async () => {
                const value = current.current;
                if (!value) return;
                return previewViral(value.id, value.storyboardRevision);
            });
        },
        generate(input: Parameters<typeof generateViral>[1]) {
            return run("提交视频生成", async () => {
                const value = current.current;
                if (value) return accept(await generateViral(value.id, input));
            });
        },
        retry() {
            return run("重试未完成片段", async () => {
                const value = current.current;
                if (value) return accept(await generateVideoReplication(value.id, { idempotencyKey: createClientUUID() }));
            });
        },
        cancel() {
            return run("取消生成", async () => {
                const value = current.current;
                if (value) return accept(await cancelVideoReplication(value.id));
            });
        },
        removeProject(id: string) {
            return run("删除策划", async () => {
                await deleteVideoReplicationProject(id);
                check();
                if (current.current?.id === id) {
                    current.current = null;
                    setProject(null);
                    localStorage.removeItem(storageKey);
                }
                return refreshList();
            });
        },
        reload() {
            return run("刷新策划", async () => {
                const value = current.current;
                if (value) accept(await getVideoReplicationProject(value.id));
                return refreshList();
            });
        },
    };
}
