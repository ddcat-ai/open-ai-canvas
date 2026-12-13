import { useId, useState, type SyntheticEvent } from "react";
import { PenLine } from "lucide-react";

import type { CanvasTheme } from "@/lib/canvas-theme";
import { agentChoiceDefaultIndex } from "@/lib/canvas/cloud-agent-plan";

import type { CloudAgentUserQuestion } from "./canvas-cloud-agent-chat-ui";

/** 服务端最多 6 个选项；序号字母留出余量。 */
const OPTION_BADGES = "ABCDEFGH";
const FREE_TEXT_PLACEHOLDER = "其它，请直接输入";

const stop = (event: SyntheticEvent) => event.stopPropagation();
/** 面板浮在画布上，按下事件不能再冒泡给画布的拖拽与框选。 */
const stopPointer = { onMouseDown: stop, onPointerDown: stop } as const;

type AgentChoiceQuestionCardProps = {
    question: CloudAgentUserQuestion;
    theme: CanvasTheme;
    disabled?: boolean;
    /** 把最终答案作为一条用户消息发出。 */
    onAnswer: (answer: string) => void;
    /** 「忽略」：不回答，也不再让这道题占着输入区上方。 */
    onIgnore: () => void;
};

function ChoiceQuestionBody({ question, theme, disabled = false, onAnswer, onIgnore }: AgentChoiceQuestionCardProps) {
    const options = question.options;
    const headingId = useId();
    const [selected, setSelected] = useState(() => agentChoiceDefaultIndex(options));
    // 答案取最后一次明确的选择：在「其它」里输入，或点某个选项。点选项后输入框里留下的文字不再算数，
    // 聚焦输入框也不算改选——键盘路过它时不能把答案悄悄换掉。
    const [custom, setCustom] = useState("");
    const [customSelected, setCustomSelected] = useState(false);
    const customAnswer = customSelected ? custom.trim() : "";
    return (
        <section className="agent-choice-question" style={{ color: theme.node.text }} data-canvas-no-zoom aria-labelledby={headingId}>
            <p id={headingId} className="agent-choice-question-heading">
                {question.question}
            </p>
            <div className="agent-choice-question-options" role="group" aria-label="候选项" data-canvas-wheel-scroll>
                {options.map((option, index) => (
                    <button
                        key={`${index}:${option.label}`}
                        type="button"
                        className="agent-choice-question-option"
                        aria-pressed={!customAnswer && index === selected}
                        disabled={disabled}
                        {...stopPointer}
                        onClick={(event) => {
                            stop(event);
                            setSelected(index);
                            setCustomSelected(false);
                        }}
                    >
                        <span className="agent-choice-question-badge" aria-hidden="true">
                            {OPTION_BADGES[index]}
                        </span>
                        <span className="agent-choice-question-option-copy">
                            <span className="agent-choice-question-option-text">{option.label}</span>
                            {option.detail ? <span className="agent-choice-question-option-detail">{option.detail}</span> : null}
                        </span>
                    </button>
                ))}
                {question.allowFreeform === false ? null : (
                    <label className="agent-choice-question-option agent-choice-question-free" data-active={customAnswer ? "" : undefined} data-disabled={disabled ? "" : undefined} {...stopPointer}>
                        <span className="agent-choice-question-badge" aria-hidden="true">
                            <PenLine />
                        </span>
                        <input
                            className="agent-choice-question-input"
                            value={custom}
                            placeholder={FREE_TEXT_PLACEHOLDER}
                            aria-label={FREE_TEXT_PLACEHOLDER}
                            disabled={disabled}
                            onChange={(event) => {
                                setCustom(event.target.value);
                                setCustomSelected(true);
                            }}
                        />
                    </label>
                )}
            </div>
            <div className="agent-choice-question-actions">
                <button
                    type="button"
                    className="agent-choice-question-skip"
                    disabled={disabled}
                    {...stopPointer}
                    onClick={(event) => {
                        stop(event);
                        onIgnore();
                    }}
                >
                    忽略
                </button>
                <button
                    type="button"
                    className="agent-choice-question-submit"
                    style={{ background: theme.accent.primary, color: theme.accent.onPrimary }}
                    disabled={disabled || (!customAnswer && !options[selected])}
                    {...stopPointer}
                    onClick={(event) => {
                        stop(event);
                        onAnswer(customAnswer || options[selected].label);
                    }}
                >
                    继续
                </button>
            </div>
        </section>
    );
}

/**
 * ask_user 的单选提问：预选模型推荐的那一项，选中后再点「继续」才发送，不会点一下就发出去。
 * 「其它」一栏可以直接输入自己的答案；「忽略」不回答。只接收 props，发送与忽略由面板处理。
 */
export function AgentChoiceQuestionCard(props: AgentChoiceQuestionCardProps) {
    // 换一道题就换一份选中状态和「其它」输入，不需要 effect 清理。
    return <ChoiceQuestionBody key={props.question.questionId || props.question.question} {...props} />;
}
