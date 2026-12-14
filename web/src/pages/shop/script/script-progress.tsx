import { useLayoutEffect, useEffect, useState, useRef } from "react";
import { Check, Clapperboard, ScanLine, Sparkles } from "lucide-react";
import { useReducedMotion } from "motion/react";
import type { ViralPlan } from "@/pages/ecommerce/video/use-viral-plan";
import { SCRIPT_FORMATS } from "../script-formats";

export function ScriptProgress({ p }: { p: ViralPlan }) {
    const project = p.project;
    const direct = p.options.mode === "direct" || project?.parameters.viral?.mode === "direct";
    const writing = (project?.progress || 0) >= 60 && project?.status === "analyzing";
    const searching = (project?.progress || 0) >= (p.storyRunning ? 32 : 36) && !writing;
    const stage = project?.status === "analyzing" || project?.stage === "正在提交视频" ? project.stage : p.storyRunning ? "正在提交剧情设定" : p.scriptRunning ? "正在提交脚本策划" : "正在提交素材";
    const actual = project?.analysisPreview || "";
    const reduced = useReducedMotion();
    const started = project?.status === "analyzing" ? Date.parse(project.analysisStartedAt || "") : NaN;
    const [now, setNow] = useState(() => Date.now());
    const elapsed = Number.isFinite(started) ? Math.max(0, Math.floor((now - started) / 1000)) : null;
    const [count, setCount] = useState(0);
    const scroll = useRef<HTMLDivElement>(null);
    const phase = writing ? "script" : "recognize";
    const format = SCRIPT_FORMATS.find((item) => item.id === p.options.format)?.label || "自由创作";
    const steps = p.storyRunning
        ? [p.options.webSearch ? "商品与近期参考" : "商品与受众", "五案构思", "独立评选", "展开剧情", "核验成稿", "保存依据"]
        : p.scriptRunning
          ? ["匹配相关知识", "安排开场与节奏", "核对动作与对白"]
          : ["读取素材", "识别主体细节", "整理创作依据"];
    const percent = project?.status === "analyzing" ? project.progress || 0 : 0;
    const activeStep = p.storyRunning ? (percent === 56 ? 1 : percent === 84 ? 3 : [46, 52, 61, 76, 95].filter((value) => percent >= value).length) : writing ? 2 : searching ? 1 : 0;
    const [phaseStart, setPhaseStart] = useState(Date.now);
    useEffect(() => setPhaseStart(Date.now()), [stage, started]);
    useEffect(() => setCount(0), [phase]);
    useEffect(() => {
        if (!Number.isFinite(started)) return;
        setNow(Date.now());
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [started]);
    useEffect(() => {
        if (reduced || count >= actual.length) return;
        const timer = window.setTimeout(() => setCount((value) => Math.min(actual.length, value + Math.max(1, Math.floor((actual.length - value) / 35)))), 28);
        return () => window.clearTimeout(timer);
    }, [actual.length, count, reduced]);
    useLayoutEffect(() => {
        if (scroll.current) scroll.current.scrollTop = scroll.current.scrollHeight;
    }, [count, actual]);
    return (
        <section className="ss-run-progress" data-phase={phase}>
            <div className="ss-run-heading">
                <span className="ss-run-emblem" aria-hidden="true">
                    {writing ? <Clapperboard size={22} /> : searching ? <Sparkles size={22} /> : <ScanLine size={22} />}
                </span>
                <div>
                    <h3>{p.storyRunning ? "灵犀中枢 3.0 · 智能导演" : p.scriptRunning ? "把想法写成分镜" : "从素材里找到创作线索"}</h3>
                    <p>
                        {format} · {p.options.platform || "平台待匹配"}
                    </p>
                </div>
                {elapsed !== null ? <small aria-hidden="true">{elapsed} 秒</small> : null}
            </div>
            <ol className="ss-run-steps" aria-label="当前任务阶段">
                {steps.map((label, index) => (
                    <li key={label} data-state={index < activeStep ? "done" : index === activeStep ? "active" : "pending"}>
                        <span aria-hidden="true">{index < activeStep ? <Check size={12} /> : index + 1}</span>
                        {label}
                    </li>
                ))}
            </ol>
            <div role="status" className="ss-run-stage">
                <i className="ss-run-status-dot" aria-hidden="true" />
                <span>
                    {stage}
                    {p.storyRunning && elapsed !== null ? ` · 本步骤 ${Math.max(0, Math.floor((now - phaseStart) / 1000))} 秒` : ""}
                </span>
            </div>
            {p.storyRunning && elapsed !== null && (
                <small className="ss-run-note">
                    第 {activeStep + 1} 步 / 共 {steps.length} 步 · 可关闭窗口，后台会继续处理
                </small>
            )}
            {writing && !direct && !p.storyRunning ? <small className="ss-run-note">按{format}的叙事结构展开，画面内容会陆续显示</small> : null}
            {actual ? (
                <div className="ss-typing" ref={scroll} aria-label="模型输出预览">
                    <p>
                        {reduced ? actual : actual.slice(0, count)}
                        <i className="ss-caret-blink" aria-hidden="true" />
                    </p>
                </div>
            ) : (
                <div className="ss-run-skeleton" aria-hidden="true">
                    <i />
                    <i />
                    <i />
                </div>
            )}
        </section>
    );
}
