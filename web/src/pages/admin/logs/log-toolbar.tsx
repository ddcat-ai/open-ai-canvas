import { Button } from "antd";
import { Activity, Columns3, ListFilter, ReceiptText } from "lucide-react";
import { useId, useState, type ReactNode } from "react";

import { AdminSearchInput } from "../components/admin-search-input";
import { AdminFilterChip } from "../components/admin-ui";
import type { LogView } from "./log-view";

const views = [
    { value: "troubleshoot", label: "排障", icon: Activity },
    { value: "billing", label: "计费", icon: ReceiptText },
    { value: "all", label: "全部字段", icon: Columns3 },
] as const;

type LogToolbarProps = {
    view: LogView;
    onViewChange: (view: LogView) => void;
    keyword: string;
    onSearch: (value: string) => void;
    activeFilters: { key: string; label: string; onRemove: () => void }[];
    onReset: () => void;
    children: ReactNode;
};

export function LogToolbar({ view, onViewChange, keyword, onSearch, activeFilters, onReset, children }: LogToolbarProps) {
    const [open, setOpen] = useState(false);
    const filtersId = useId();

    return (
        <div className="admin-log-toolbar">
            <div className="admin-log-toolbar-line">
                <div className="admin-log-views" role="radiogroup" aria-label="请求明细视图">
                    {views.map(({ value, label, icon: Icon }) => (
                        <label className="admin-log-view" key={value}>
                            <input type="radio" className="sr-only" name="request-log-view" checked={view === value} value={value} onChange={() => onViewChange(value)} />
                            <span>
                                <Icon className="size-4" aria-hidden="true" />
                                {label}
                            </span>
                        </label>
                    ))}
                </div>
                <div className="admin-log-query">
                    <AdminSearchInput aria-label="搜索请求明细" placeholder="搜索用户、模型或请求号" title="支持搜索用户、渠道、模型、路径和请求号" value={keyword} onValueChange={onSearch} />
                    <Button className="admin-log-filter-toggle" aria-expanded={open} aria-controls={filtersId} icon={<ListFilter className="size-4" aria-hidden="true" />} onClick={() => setOpen((current) => !current)}>
                        筛选{activeFilters.length > 0 ? <span className="admin-log-filter-count">{activeFilters.length}</span> : null}
                    </Button>
                </div>
            </div>
            <div id={filtersId} className="admin-log-filter-fields" hidden={!open}>
                {children}
            </div>
            {activeFilters.length > 0 ? (
                <div className="admin-log-active-filters" aria-label="已应用的筛选条件" role="group">
                    {activeFilters.map(({ key, label, onRemove }) => (
                        <AdminFilterChip key={key} label={label} onRemove={onRemove} />
                    ))}
                    <Button type="text" size="small" onClick={onReset}>
                        清空筛选
                    </Button>
                </div>
            ) : null}
        </div>
    );
}

export function LogFilterField({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div className="admin-log-filter-field">
            <span>{label}</span>
            {children}
        </div>
    );
}
