import dayjs from "dayjs";
import type { ReactNode } from "react";

export function AdminRecordCell({ primary, secondary }: { primary: ReactNode; secondary?: ReactNode }) {
    return (
        <div className="admin-record-cell">
            <div className="admin-record-primary" title={typeof primary === "string" ? primary : undefined}>
                {primary}
            </div>
            {secondary != null && secondary !== false && secondary !== "" && (
                <div className="admin-record-secondary" title={typeof secondary === "string" ? secondary : undefined}>
                    {secondary}
                </div>
            )}
        </div>
    );
}

export function AdminRecordTime({ value }: { value: string }) {
    const date = dayjs(value);
    if (!value || !date.isValid()) return <span className="admin-record-secondary">—</span>;
    return (
        <time className="admin-record-time" dateTime={value} title={date.format("YYYY-MM-DD HH:mm:ss Z")}>
            <span>{date.format("HH:mm:ss")}</span>
            <span className="admin-record-secondary">{date.format("YYYY-MM-DD")}</span>
        </time>
    );
}

export function AdminFieldTag({ children }: { children: ReactNode }) {
    return (
        <span className="admin-field-tag" title={typeof children === "string" ? children : undefined}>
            {children}
        </span>
    );
}

export function AdminRecordFacts({ title, entries }: { title: string; entries: ReadonlyArray<readonly [string, ReactNode]> }) {
    return (
        <section className="admin-record-section" aria-label={title}>
            <h2>{title}</h2>
            <dl className="admin-record-facts">
                {entries.map(([label, value]) => (
                    <div key={label}>
                        <dt>{label}</dt>
                        <dd>{value}</dd>
                    </div>
                ))}
            </dl>
        </section>
    );
}
