import { App, Input } from "antd";
import { Bot, Check, ChevronDown, ChevronUp, Copy, Search, Sparkles, Terminal, Wrench } from "lucide-react";
import { useMemo, useState } from "react";

import { AGENT_INTEGRATION_GUIDES, buildCliCommands, CLI_DOMAINS, CLI_EXIT_CODES, CLI_GLOBAL_FLAGS, MCP_TOOLS_LIST, type AgentGuideId, type CliDomainId } from "./bridge-cli-docs-data";

function CopyCodeBlock({ title, code, cardKey, copiedKey, onCopy }: { title: string; code: string; cardKey: string; copiedKey: string | null; onCopy: (text: string, label: string, key: string) => void }) {
    const isCopied = copiedKey === cardKey;
    return (
        <div className="bridge-guide-code-card">
            <div className="bridge-guide-code-head">
                <span className="bridge-guide-code-title">
                    <span className="bridge-guide-code-dot" aria-hidden="true" />
                    <span>{title}</span>
                </span>
                <button type="button" className={`bridge-guide-copy-btn ${isCopied ? "is-copied" : ""}`} onClick={() => onCopy(code, title, cardKey)} aria-label={`复制 ${title}`}>
                    {isCopied ? <Check className="size-3.5" aria-hidden="true" /> : <Copy className="size-3.5" aria-hidden="true" />}
                    <span>{isCopied ? "已复制" : "复制"}</span>
                </button>
            </div>
            <pre className="bridge-guide-code-body">
                <code>{code}</code>
            </pre>
        </div>
    );
}

export function BridgeAgentDocsSection({ origin }: { origin: string }) {
    const { message } = App.useApp();
    const [agentId, setAgentId] = useState<AgentGuideId>("claude");
    const [copiedKey, setCopiedKey] = useState<string | null>(null);
    const [mcpToolsOpen, setMcpToolsOpen] = useState(false);

    const activeAgent = useMemo(() => AGENT_INTEGRATION_GUIDES.find((a) => a.id === agentId) ?? AGENT_INTEGRATION_GUIDES[0], [agentId]);

    const handleCopy = (text: string, label: string, key: string) => {
        void navigator.clipboard
            ?.writeText(text)
            .then(() => {
                setCopiedKey(key);
                message.success(`已复制${label}`);
                window.setTimeout(() => {
                    setCopiedKey((cur) => (cur === key ? null : cur));
                }, 1800);
            })
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    return (
        <section className="bridge-guide-card" aria-label="不同 AI Agent 对接指南">
            <header className="bridge-guide-header">
                <div className="min-w-0">
                    <div className="bridge-guide-heading">
                        <Bot className="size-4 shrink-0" aria-hidden="true" />
                        <h2>不同 AI Agent 对接指南</h2>
                        <span className="bridge-chip is-ok">支持 6 大主流 Agent</span>
                        <span className="bridge-chip is-mono">18 个 MCP 工具 + 多文件 Skill Pack</span>
                    </div>
                    <p className="bridge-guide-subtitle">所有 Agent 共享同一份本机绑定凭证（零密码、401 自动 Ed25519 续期）。推荐同时安装「多文件 Skill Pack」与「stdio MCP」，也可以直接在影绘 Bridge 桌面端「Agent 与 CLI 接入」页一键勾选武装。</p>
                </div>
            </header>

            <div className="bridge-segmented" role="tablist" aria-label="选择 AI Agent">
                {AGENT_INTEGRATION_GUIDES.map((ag) => (
                    <button key={ag.id} type="button" role="tab" aria-selected={agentId === ag.id} className={`bridge-seg-btn is-sm ${agentId === ag.id ? "is-active" : ""}`} onClick={() => setAgentId(ag.id)}>
                        <span>{ag.name}</span>
                    </button>
                ))}
            </div>

            <div className="bridge-agent-panel">
                <div className="bridge-agent-meta-grid">
                    <div className="bridge-agent-meta-cell">
                        <span className="bridge-agent-meta-label">接入方式</span>
                        <div className="flex flex-wrap gap-1.5">
                            {activeAgent.modes.map((m) => (
                                <span key={m} className="bridge-chip is-ok">
                                    {m}
                                </span>
                            ))}
                        </div>
                    </div>
                    <div className="bridge-agent-meta-cell">
                        <span className="bridge-agent-meta-label">Skill Pack 安装目录</span>
                        <code className="bridge-inline-code">{activeAgent.skillPath}</code>
                    </div>
                    <div className="bridge-agent-meta-cell">
                        <span className="bridge-agent-meta-label">MCP 配置文件位置</span>
                        <code className="bridge-inline-code">{activeAgent.mcpConfigPath}</code>
                    </div>
                </div>

                <p className="bridge-agent-summary">{activeAgent.summary}</p>

                <div className="bridge-agent-code-grid">
                    <CopyCodeBlock title={activeAgent.quickInstallTitle} code={activeAgent.quickInstallCode(origin)} cardKey={`agent-quick-${activeAgent.id}`} copiedKey={copiedKey} onCopy={handleCopy} />
                    <CopyCodeBlock title={activeAgent.manualConfigTitle} code={activeAgent.manualConfigCode(origin)} cardKey={`agent-manual-${activeAgent.id}`} copiedKey={copiedKey} onCopy={handleCopy} />
                </div>

                <div className="bridge-agent-verify-box">
                    <div className="bridge-agent-verify-head">
                        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                            <Sparkles className="size-3.5 shrink-0" aria-hidden="true" />
                            <span>接入后首句验收提示词（粘贴发给 {activeAgent.name}）</span>
                        </span>
                        <button type="button" className={`bridge-guide-copy-btn ${copiedKey === `verify-${activeAgent.id}` ? "is-copied" : ""}`} onClick={() => handleCopy(activeAgent.verifyPrompt, "验收提示词", `verify-${activeAgent.id}`)}>
                            {copiedKey === `verify-${activeAgent.id}` ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                            <span>{copiedKey === `verify-${activeAgent.id}` ? "已复制" : "复制提示词"}</span>
                        </button>
                    </div>
                    <p className="bridge-agent-verify-text">{activeAgent.verifyPrompt}</p>
                    <ul className="bridge-agent-tips">
                        {activeAgent.tips.map((tip) => (
                            <li key={tip}>{tip}</li>
                        ))}
                    </ul>
                </div>
            </div>

            {/* 18 个 stdio MCP 工具全表 */}
            <div className="bridge-mcp-accordion">
                <button type="button" className="bridge-mcp-accordion-btn" onClick={() => setMcpToolsOpen((v) => !v)} aria-expanded={mcpToolsOpen}>
                    <span className="inline-flex items-center gap-2 font-medium text-foreground">
                        <Wrench className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>查看 `yingpix-bridge mcp` 暴露的全部 {MCP_TOOLS_LIST.length} 个 stdio MCP 工具与参数</span>
                    </span>
                    {mcpToolsOpen ? <ChevronUp className="size-4" /> : <ChevronDown className="size-4" />}
                </button>
                {mcpToolsOpen ? (
                    <div className="bridge-table-wrap bridge-mcp-table-wrap">
                        <table className="bridge-table">
                            <thead>
                                <tr>
                                    <th>工具名</th>
                                    <th>模块</th>
                                    <th>参数与类型</th>
                                    <th>功能说明</th>
                                </tr>
                            </thead>
                            <tbody>
                                {MCP_TOOLS_LIST.map((t) => (
                                    <tr key={t.name}>
                                        <td>
                                            <code className="bridge-inline-code">{t.name}</code>
                                        </td>
                                        <td>
                                            <span className="bridge-chip">{t.category}</span>
                                        </td>
                                        <td>
                                            <code className="bridge-inline-code is-muted">{t.params}</code>
                                        </td>
                                        <td className="text-muted-foreground">{t.description}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                ) : null}
            </div>
        </section>
    );
}

export function BridgeCliReferenceSection({ origin }: { origin: string }) {
    const { message } = App.useApp();
    const [domainFilter, setDomainFilter] = useState<CliDomainId | "all">("all");
    const [searchQuery, setSearchQuery] = useState("");
    const [copiedKey, setCopiedKey] = useState<string | null>(null);

    const allCommands = useMemo(() => buildCliCommands(origin), [origin]);

    const filteredCommands = useMemo(() => {
        const kw = searchQuery.trim().toLowerCase();
        return allCommands.filter((cmd) => {
            if (domainFilter !== "all" && cmd.domain !== domainFilter) return false;
            if (!kw) return true;
            const hay = [cmd.command, ...(cmd.aliases ?? []), cmd.summary, cmd.notes ?? "", ...cmd.params.map((p) => `${p.name} ${p.type} ${p.description}`), ...cmd.examples.map((e) => `${e.label} ${e.command}`)].join(" ").toLowerCase();
            return hay.includes(kw);
        });
    }, [allCommands, domainFilter, searchQuery]);

    const handleCopy = (text: string, label: string, key: string) => {
        void navigator.clipboard
            ?.writeText(text)
            .then(() => {
                setCopiedKey(key);
                message.success(`已复制${label}`);
                window.setTimeout(() => {
                    setCopiedKey((cur) => (cur === key ? null : cur));
                }, 1800);
            })
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    return (
        <section className="bridge-guide-card" aria-label="CLI 全量命令参考手册">
            <header className="bridge-guide-header">
                <div className="min-w-0">
                    <div className="bridge-guide-heading">
                        <Terminal className="size-4 shrink-0" aria-hidden="true" />
                        <h2>CLI 全量命令参考手册（yingpix-bridge / 短别名 yc）</h2>
                        <span className="bridge-chip is-mono">{allCommands.length} 组命令</span>
                    </div>
                    <p className="bridge-guide-subtitle">
                        安装后可直接使用短别名 <code>yc</code>（等价于 <code>yingpix-bridge</code>）。每个命令均列出参数类型、必填/默认值、行为说明与可直接复制运行的示例。
                    </p>
                </div>
            </header>

            {/* 全局参数 + 退出码规范 */}
            <div className="bridge-cli-meta-grid">
                <div className="bridge-cli-meta-card">
                    <h3 className="bridge-cli-meta-title">全局选项（可放在命令任意位置）</h3>
                    <div className="bridge-table-wrap">
                        <table className="bridge-table is-compact">
                            <thead>
                                <tr>
                                    <th>参数</th>
                                    <th>类型</th>
                                    <th>默认</th>
                                    <th>说明</th>
                                </tr>
                            </thead>
                            <tbody>
                                {CLI_GLOBAL_FLAGS.map((flag) => (
                                    <tr key={flag.name}>
                                        <td>
                                            <code className="bridge-inline-code">{flag.name}</code>
                                        </td>
                                        <td>
                                            <span className="bridge-type-pill">{flag.type}</span>
                                        </td>
                                        <td className="text-muted-foreground">{flag.defaultValue || "—"}</td>
                                        <td className="text-muted-foreground">{flag.description}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                </div>

                <div className="bridge-cli-meta-card">
                    <h3 className="bridge-cli-meta-title">结构化退出码（供脚本与 Agent 自动分支）</h3>
                    <div className="bridge-table-wrap">
                        <table className="bridge-table is-compact">
                            <thead>
                                <tr>
                                    <th>退出码</th>
                                    <th>含义</th>
                                    <th>建议动作</th>
                                </tr>
                            </thead>
                            <tbody>
                                {CLI_EXIT_CODES.map((ec) => (
                                    <tr key={ec.code}>
                                        <td>
                                            <code className="bridge-inline-code">{ec.code}</code>
                                        </td>
                                        <td className="font-medium text-foreground">{ec.meaning}</td>
                                        <td className="text-muted-foreground">{ec.action}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                </div>
            </div>

            {/* 分类过滤 + 实时搜索 */}
            <div className="bridge-cli-toolbar">
                <div className="bridge-segmented" role="tablist" aria-label="按命令域筛选">
                    <button type="button" role="tab" aria-selected={domainFilter === "all"} className={`bridge-seg-btn is-sm ${domainFilter === "all" ? "is-active" : ""}`} onClick={() => setDomainFilter("all")}>
                        全部 ({allCommands.length})
                    </button>
                    {CLI_DOMAINS.map((d) => {
                        const cnt = allCommands.filter((c) => c.domain === d.id).length;
                        return (
                            <button key={d.id} type="button" role="tab" aria-selected={domainFilter === d.id} className={`bridge-seg-btn is-sm ${domainFilter === d.id ? "is-active" : ""}`} onClick={() => setDomainFilter(d.id)}>
                                {d.label} ({cnt})
                            </button>
                        );
                    })}
                </div>
                <div className="bridge-cli-search">
                    <Input
                        allowClear
                        prefix={<Search className="size-3.5 text-muted-foreground" aria-hidden="true" />}
                        placeholder="搜索命令、参数名或关键词（如 upload、retry、--wait）"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                    />
                </div>
            </div>

            {/* 命令详情卡片列表 */}
            {filteredCommands.length === 0 ? (
                <div className="bridge-empty-card">
                    <div>
                        <div className="bridge-empty-title">未找到匹配的 CLI 命令</div>
                        <p className="bridge-empty-desc">试试搜索 canvas、drama、resource、model、--upload 或 --wait。</p>
                    </div>
                </div>
            ) : (
                <div className="bridge-cli-list">
                    {filteredCommands.map((cmd) => {
                        const domainMeta = CLI_DOMAINS.find((d) => d.id === cmd.domain);
                        return (
                            <article key={cmd.id} className="bridge-cli-card">
                                <div className="bridge-cli-card-head">
                                    <div className="min-w-0 flex-1">
                                        <div className="flex flex-wrap items-center gap-2">
                                            {domainMeta ? <span className="bridge-chip">{domainMeta.label}</span> : null}
                                            {cmd.aliases?.map((al) => (
                                                <span key={al} className="bridge-chip is-mono">
                                                    别名: {al}
                                                </span>
                                            ))}
                                        </div>
                                        <h3 className="bridge-cli-syntax">{cmd.command}</h3>
                                        <p className="bridge-cli-summary">{cmd.summary}</p>
                                        {cmd.notes ? <p className="bridge-cli-note">提示：{cmd.notes}</p> : null}
                                    </div>
                                </div>

                                {cmd.params.length > 0 ? (
                                    <div className="bridge-cli-block">
                                        <div className="bridge-cli-block-label">参数说明</div>
                                        <div className="bridge-table-wrap">
                                            <table className="bridge-table is-compact">
                                                <thead>
                                                    <tr>
                                                        <th>参数</th>
                                                        <th>类型</th>
                                                        <th>必填 / 默认</th>
                                                        <th>说明</th>
                                                    </tr>
                                                </thead>
                                                <tbody>
                                                    {cmd.params.map((p) => (
                                                        <tr key={p.name}>
                                                            <td>
                                                                <code className="bridge-inline-code">{p.name}</code>
                                                            </td>
                                                            <td>
                                                                <span className="bridge-type-pill">{p.type}</span>
                                                            </td>
                                                            <td>{p.required ? <span className="bridge-chip is-warn">必填</span> : <span className="text-muted-foreground text-[12px]">{p.defaultValue ? `默认 ${p.defaultValue}` : "可选"}</span>}</td>
                                                            <td className="text-muted-foreground">{p.description}</td>
                                                        </tr>
                                                    ))}
                                                </tbody>
                                            </table>
                                        </div>
                                    </div>
                                ) : null}

                                <div className="bridge-cli-block">
                                    <div className="bridge-cli-block-label">使用示例</div>
                                    <div className="bridge-cli-examples">
                                        {cmd.examples.map((ex, idx) => (
                                            <CopyCodeBlock key={`${cmd.id}-ex-${idx}`} title={ex.label} code={ex.command} cardKey={`${cmd.id}-ex-${idx}`} copiedKey={copiedKey} onCopy={handleCopy} />
                                        ))}
                                    </div>
                                </div>

                                {cmd.sampleOutput ? (
                                    <div className="bridge-cli-block">
                                        <div className="bridge-cli-block-label">典型 JSON 输出</div>
                                        <pre className="bridge-cli-sample-json">
                                            <code>{cmd.sampleOutput}</code>
                                        </pre>
                                    </div>
                                ) : null}
                            </article>
                        );
                    })}
                </div>
            )}
        </section>
    );
}
