import { AutoComplete, Input } from "antd";
import type { InputRef } from "antd";
import { Search } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";

import { searchAdminNavigation, type AdminSearchEntry } from "../lib/navigation-search";
import "./admin-global-search.css";

export function AdminGlobalSearch({ entries }: { entries: readonly AdminSearchEntry[] }) {
    const navigate = useNavigate();
    const inputRef = useRef<InputRef>(null);
    const [query, setQuery] = useState("");
    const results = searchAdminNavigation(entries, query);

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
                event.preventDefault();
                inputRef.current?.focus();
            }
        };
        window.addEventListener("keydown", onKeyDown);
        return () => window.removeEventListener("keydown", onKeyDown);
    }, []);

    return (
        <div className="admin-global-search" role="search" aria-label="后台页面搜索">
            <AutoComplete<string, { value: string; label: ReactNode; disabled?: boolean }>
                value={query}
                onChange={setQuery}
                allowClear
                virtual={false}
                showSearch={{ filterOption: false }}
                options={
                    results.length
                        ? results.map((entry) => ({
                              value: entry.path,
                              label: (
                                  <span className="admin-global-search-result">
                                      <strong>{entry.label}</strong>
                                      <small>{entry.group}</small>
                                  </span>
                              ),
                          }))
                        : [{ value: "", disabled: true, label: <span role="status">未找到对应后台页面，请更换关键词</span> }]
                }
                onSelect={(path) => {
                    if (!entries.some((entry) => entry.path === path)) return;
                    setQuery("");
                    navigate(path);
                }}
            >
                <Input ref={inputRef} aria-label="搜索后台页面" placeholder="快速跳转页面…" prefix={<Search className="size-3.5 text-[var(--admin-text-muted)]" aria-hidden="true" />} suffix={!query ? <kbd className="admin-kbd">⌘K</kbd> : undefined} />
            </AutoComplete>
        </div>
    );
}
