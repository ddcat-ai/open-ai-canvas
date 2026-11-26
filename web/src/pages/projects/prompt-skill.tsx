import { useUserStore } from "@/stores/use-user-store";
import { useSkillAdministrationAccess, useSkillLibraryAccess } from "@/lib/skill-access";
import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button, Input } from "antd";
import { BookMarked, FileText, PenLine, Search, X } from "lucide-react";
import { Link } from "react-router";

import { AppModal } from "@/components/ui/product/app-modal";
import { isWritingMethodFile } from "@/lib/skills/skill-method-files";
import type { DramaSkillRef } from "@/services/api/drama";
import { getSkillFile, listAddedSkills, listSkillFiles } from "@/services/api/skills";

/** 加载写作技能的文字步骤：资产提取（作品圣经）、分镜拆分（每集剧本）、剧情段视频提示词。 */
export type DramaSkillStep = "bible" | "plan" | "script" | "prompt";

const STEP_COPY: Record<DramaSkillStep, { title: string; detail: string; empty: string; foot: string }> = {
    plan: {
        title: "选择分集规划技能",
        detail: "选择分集方法，用于按目标时长安排事件与跨章节的分集界线。",
        empty: "未选择技能，按内置规则分集。",
        foot: "用于小说自动分集，只影响之后规划的章节。",
    },
    bible: {
        title: "选择资产提取技能",
        detail: "选择提取角色、道具与场景的方法。带有对应分步手册的技能会一并读取这些手册，单次总计最多 16000 字。",
        empty: "未选择技能，按内置规则提取角色、道具与场景。",
        foot: "只在建立作品圣经时使用；作品圣经建好后修改不会重新提取。",
    },
    script: {
        title: "选择分镜拆分技能",
        detail: "选择拆镜方法，用于填写制作台镜头表。配有制作台或导演机位手册的技能会同时读取同包方法，总计最多 16000 字。",
        empty: "未选择技能，按内置规则拆分镜头。",
        foot: "对之后改编的集生效；已改编的集可在剧本页“重新改编”。",
    },
    prompt: {
        title: "选择视频提示词技能",
        detail: "选择提示词方法或指定模型的写作手册。制作台可搭配同包的表演、运镜和模型方法，总计最多 16000 字。",
        empty: "未选择技能，按内置格式撰写（视觉与首帧、站位轴线、角色道具、光源声音、逐镜时间码）。",
        foot: "修改后对之后撰写的剧情段生效；已写好的段可在分镜页多选后“重新撰写提示词”。",
    },
};

/**
 * 文字步骤通过技能 ID 和文件路径选择写作方法。
 * 保存的是技能与文件引用，在技能库里修改自己的技能后，下一次执行就会读到新内容。
 */
export function PromptSkillField(props: Parameters<typeof AuthorizedPromptSkillField>[0]) {
    const allowed = useSkillLibraryAccess();
    const hydrated = useUserStore((state) => state.hydrated);
    const userId = useUserStore((state) => state.user?.id);
    useEffect(() => {
        if (hydrated && !allowed && props.value) props.onChange(undefined);
    }, [allowed, hydrated, props.value, props.onChange]);
    return allowed ? <AuthorizedPromptSkillField key={userId} {...props} /> : null;
}

function AuthorizedPromptSkillField({ value, onChange, step = "prompt", compact }: { value?: DramaSkillRef; onChange: (value?: DramaSkillRef) => void; step?: DramaSkillStep; compact?: boolean }) {
    const canManage = useSkillAdministrationAccess();
    const [open, setOpen] = useState(false);
    const copy = STEP_COPY[step];
    return (
        <div className={`drama-pskill ${compact ? "is-compact" : ""}`}>
            {value ? (
                <div className="drama-pskill-current">
                    <BookMarked className="size-4 shrink-0 text-[var(--workspace-accent)]" aria-hidden />
                    <div className="min-w-0">
                        <strong>{value.skillName || value.skillId}</strong>
                        <span title={value.path}>{value.path}</span>
                    </div>
                    {canManage ? (
                        <Link to={`/skills/${encodeURIComponent(value.skillId)}/edit`} target="_blank" rel="noreferrer" className="drama-pskill-edit" aria-label="在技能工作台编辑" title="在技能工作台编辑">
                            <PenLine className="size-3.5" />
                        </Link>
                    ) : null}
                    <Button size="small" onClick={() => setOpen(true)}>
                        更换
                    </Button>
                    <Button size="small" type="text" icon={<X className="size-3.5" />} aria-label="不使用技能" onClick={() => onChange(undefined)} />
                </div>
            ) : (
                <div className="drama-pskill-current is-empty">
                    <span>{compact ? "内置规则" : copy.empty}</span>
                    <Button size="small" icon={<BookMarked className="size-3.5" />} onClick={() => setOpen(true)}>
                        选择技能
                    </Button>
                </div>
            )}
            <PromptSkillModal
                open={open}
                step={step}
                initial={value}
                onClose={() => setOpen(false)}
                onPick={(ref) => {
                    onChange(ref);
                    setOpen(false);
                }}
            />
        </div>
    );
}

function PromptSkillModal({ open, step, initial, onClose, onPick }: { open: boolean; step: DramaSkillStep; initial?: DramaSkillRef; onClose: () => void; onPick: (value: DramaSkillRef) => void }) {
    const copy = STEP_COPY[step];
    const [keyword, setKeyword] = useState("");
    const [skillId, setSkillId] = useState(initial?.skillId || "");
    const [path, setPath] = useState(initial?.path || "");
    useEffect(() => {
        if (!open) return;
        setSkillId(initial?.skillId || "");
        setPath(initial?.path || "");
    }, [initial, open]);
    const skillsQuery = useQuery({ queryKey: ["skills", "added"], queryFn: listAddedSkills, enabled: open, staleTime: 30_000 });
    const skills = useMemo(() => (skillsQuery.data?.skills || []).filter((skill) => !keyword.trim() || `${skill.skillName} ${skill.description}`.toLowerCase().includes(keyword.trim().toLowerCase())), [keyword, skillsQuery.data]);
    const skill = skillsQuery.data?.skills.find((item) => item.skillId === skillId);
    const filesQuery = useQuery({ queryKey: ["skills", skillId, "files"], queryFn: () => listSkillFiles(skillId), enabled: open && Boolean(skillId), staleTime: 60_000 });
    const files = (filesQuery.data?.files || []).filter(isWritingMethodFile);
    // 选中技能后默认定位到 SKILL.md，这是技能的主说明。
    useEffect(() => {
        if (!skillId || path || !files.length) return;
        setPath((files.find((file) => file.path.toLowerCase() === "skill.md") || files[0]).path);
    }, [files, path, skillId]);
    const fileQuery = useQuery({ queryKey: ["skills", skillId, "file", path], queryFn: () => getSkillFile(skillId, path), enabled: open && Boolean(skillId && path), staleTime: 60_000 });
    const content = fileQuery.data?.file.content || "";
    const charCount = [...content].length;
    return (
        <AppModal open={open} onCancel={onClose} footer={null} width={1080} flush title={null} centered>
            <div className="drama-skill-import">
                <header className="drama-skill-import-head">
                    <div>
                        <strong>{copy.title}</strong>
                        <span>{copy.detail}</span>
                    </div>
                </header>
                <div className="drama-skill-import-body">
                    <aside>
                        <Input size="small" prefix={<Search className="size-3.5" />} allowClear placeholder="搜索已添加的技能" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
                        <div className="drama-skill-import-list thin-scrollbar">
                            {skills.map((item) => (
                                <button
                                    key={item.skillId}
                                    type="button"
                                    aria-pressed={item.skillId === skillId}
                                    onClick={() => {
                                        setSkillId(item.skillId);
                                        setPath("");
                                    }}
                                >
                                    <strong>{item.skillName}</strong>
                                    <span>{item.description || "—"}</span>
                                </button>
                            ))}
                            {!skillsQuery.isLoading && !skills.length ? <div className="drama-skill-import-empty">还没有添加技能，可在「技能」页面添加后再选择。</div> : null}
                        </div>
                    </aside>
                    <aside>
                        <div className="drama-skill-import-caption">{skill ? `${skill.skillName} · ${files.length} 份文本` : "文件"}</div>
                        <div className="drama-skill-import-list thin-scrollbar">
                            {files.map((file) => (
                                <button key={file.path} type="button" className="is-file" aria-pressed={file.path === path} onClick={() => setPath(file.path)}>
                                    <FileText className="size-3.5 shrink-0" />
                                    <span title={file.path}>{file.path}</span>
                                </button>
                            ))}
                            {skillId && !filesQuery.isLoading && !files.length ? <div className="drama-skill-import-empty">这个技能没有文本文件。</div> : null}
                            {!skillId ? <div className="drama-skill-import-empty">先在左侧选择技能</div> : null}
                        </div>
                    </aside>
                    <section>
                        <div className="drama-skill-import-caption">
                            {path || "原文"}
                            {content ? (
                                <span>
                                    原文 {charCount.toLocaleString("zh-CN")} 字{charCount > 16000 ? " · 发送时按字数上限截取" : ""}
                                </span>
                            ) : null}
                        </div>
                        <pre className="drama-skill-import-content thin-scrollbar">{fileQuery.isLoading ? "正在读取…" : content || "选择文件后在这里查看全文。"}</pre>
                    </section>
                </div>
                <footer className="drama-skill-import-foot">
                    <span>{copy.foot}</span>
                    <Button onClick={onClose}>取消</Button>
                    <Button type="primary" disabled={!skill || !path || !content} onClick={() => skill && onPick({ skillId: skill.skillId, skillName: skill.skillName, path })}>
                        使用这个文件
                    </Button>
                </footer>
            </div>
        </AppModal>
    );
}
