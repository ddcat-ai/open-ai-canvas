import type { ReactNode } from "react";

import "./commerce-rail-icon.css";

const artwork = {
    hot: <path d="M4 20V10h4v10zm6 0V4h4v16zm6 0v-7h4v7z" />,
    home: (
        <>
            <path opacity=".45" d="m2.7 9.1 8-6a2.2 2.2 0 0 1 2.6 0l8 6a1.2 1.2 0 0 1-1.4 1.9l-7.9-5.9L4.1 11a1.2 1.2 0 0 1-1.4-1.9Z" />
            <path d="M5 11.8 12 6.6l7 5.2v6.7a2.5 2.5 0 0 1-2.5 2.5h-2v-4.8a2.5 2.5 0 0 0-5 0V21h-2A2.5 2.5 0 0 1 5 18.5Z" />
        </>
    ),
    spark: (
        <>
            <path d="M9.8 4.1a.7.7 0 0 1 1.3 0l1.6 4.1a3.2 3.2 0 0 0 1.8 1.8l4.1 1.6a.7.7 0 0 1 0 1.3l-4.1 1.5a3.2 3.2 0 0 0-1.8 1.9l-1.6 4a.7.7 0 0 1-1.3 0l-1.6-4a3.2 3.2 0 0 0-1.8-1.9l-4.1-1.5a.7.7 0 0 1 0-1.3L6.4 10a3.2 3.2 0 0 0 1.8-1.8Z" />
            <path opacity=".55" d="M18.6 2.7a.4.4 0 0 1 .8 0l.7 1.8 1.8.7a.4.4 0 0 1 0 .8l-1.8.7-.7 1.8a.4.4 0 0 1-.8 0l-.7-1.8-1.8-.7a.4.4 0 0 1 0-.8l1.8-.7Z" />
        </>
    ),
    detail: (
        <>
            <path opacity=".42" d="M14.4 3H17a3 3 0 0 1 3 3v11a3 3 0 0 1-3 3h-.4A4.4 4.4 0 0 0 18 16.8V6.6A3.7 3.7 0 0 0 14.4 3Z" />
            <path
                fillRule="evenodd"
                d="M7 4h7a2.7 2.7 0 0 1 2.7 2.7v11.6A2.7 2.7 0 0 1 14 21H7a2.7 2.7 0 0 1-2.7-2.7V6.7A2.7 2.7 0 0 1 7 4Zm.2 4a1 1 0 0 1 1-1h4.6a1 1 0 0 1 1 1v3.3a1 1 0 0 1-1 1H8.2a1 1 0 0 1-1-1Zm.1 7.1a.8.8 0 0 1 .8-.8h4.8a.8.8 0 0 1 0 1.6H8.1a.8.8 0 0 1-.8-.8Zm0 2.5a.8.8 0 0 1 .8-.8h2.6a.8.8 0 0 1 0 1.6H8.1a.8.8 0 0 1-.8-.8Z"
            />
        </>
    ),
    canvas: (
        <>
            <path opacity=".55" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" d="M8 3.7H6.1a2.4 2.4 0 0 0-2.4 2.4V8M16 3.7h1.9a2.4 2.4 0 0 1 2.4 2.4V8M3.7 16v1.9a2.4 2.4 0 0 0 2.4 2.4H8M20.3 16v1.9a2.4 2.4 0 0 1-2.4 2.4H16" />
            <rect x="7.5" y="7.5" width="9" height="9" rx="2.4" transform="rotate(-12 12 12)" />
        </>
    ),
    video: (
        <>
            <path opacity=".45" d="M15.5 4h2.7a3 3 0 0 1 3 3v7.7a3 3 0 0 1-2.3 2.9V9.2A4.7 4.7 0 0 0 14.2 4.5h-5a3 3 0 0 1 1.6-.5Z" />
            <path fillRule="evenodd" d="M5.9 6h8.3a3.2 3.2 0 0 1 3.2 3.2v7.6a3.2 3.2 0 0 1-3.2 3.2H5.9a3.2 3.2 0 0 1-3.2-3.2V9.2A3.2 3.2 0 0 1 5.9 6Zm2.9 4.2a.7.7 0 0 0-1 .6v4.4a.7.7 0 0 0 1 .6l3.8-2.2a.7.7 0 0 0 0-1.2Z" />
        </>
    ),
    script: (
        <>
            <path
                fillRule="evenodd"
                d="M6.7 3h8.5A2.8 2.8 0 0 1 18 5.8V9l-6.9 6.9-.8 3.7a1.5 1.5 0 0 0 .2 1.4H6.7a2.8 2.8 0 0 1-2.8-2.8V5.8A2.8 2.8 0 0 1 6.7 3Zm.4 5a.8.8 0 0 1 .8-.8H14a.8.8 0 1 1 0 1.6H7.9a.8.8 0 0 1-.8-.8Zm0 3.5a.8.8 0 0 1 .8-.8h3.7a.8.8 0 1 1 0 1.6H7.9a.8.8 0 0 1-.8-.8Z"
            />
            <path opacity=".64" d="m12.6 16.7 6.5-6.5a1.6 1.6 0 0 1 2.2 2.2l-6.5 6.5-2.7.8a.3.3 0 0 1-.4-.4Z" />
        </>
    ),
    folder: (
        <>
            <path opacity=".45" d="M3.1 9.7V7a2.7 2.7 0 0 1 2.7-2.7h3.3c.7 0 1.3.3 1.8.8l1.3 1.3h5.5A2.7 2.7 0 0 1 20.4 9h-.2a3.7 3.7 0 0 0-1.4-.3H5.5c-.9 0-1.7.4-2.4 1Z" />
            <path fillRule="evenodd" d="M5.5 10.2h13.3a2.4 2.4 0 0 1 2.4 2.8l-.9 4.6a2.7 2.7 0 0 1-2.7 2.2H6.7A2.7 2.7 0 0 1 4 17.6L3.1 13a2.4 2.4 0 0 1 2.4-2.8ZM9 14.7c0-.4.4-.8.8-.8h4.4a.8.8 0 0 1 0 1.6H9.8a.8.8 0 0 1-.8-.8Z" />
        </>
    ),
} satisfies Record<string, ReactNode>;

export type CommerceRailIconName = keyof typeof artwork;

export function CommerceRailIcon({ name }: { name: CommerceRailIconName }) {
    return (
        <svg className="ms-commerce-icon" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" focusable="false">
            {artwork[name]}
        </svg>
    );
}

export function CommerceModeGlyph({ className }: { className?: string }) {
    return (
        <svg className={className} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" focusable="false">
            <path opacity=".55" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" d="M8.3 8.6V6.8a3.7 3.7 0 0 1 7.4 0v1.8" />
            <path
                fillRule="evenodd"
                d="M5.5 7.5h13a2 2 0 0 1 2 2.2l-1 8a3.3 3.3 0 0 1-3.2 2.8H7.7a3.3 3.3 0 0 1-3.3-2.8l-.9-8a2 2 0 0 1 2-2.2Zm5.9 3.5a.6.6 0 0 1 1.2 0l.6 1.6c.2.4.5.8.9.9l1.6.6a.6.6 0 0 1 0 1.2l-1.6.6c-.4.2-.7.5-.9.9l-.6 1.6a.6.6 0 0 1-1.2 0l-.6-1.6a1.7 1.7 0 0 0-.9-.9l-1.6-.6a.6.6 0 0 1 0-1.2l1.6-.6c.4-.1.7-.5.9-.9Z"
            />
        </svg>
    );
}
