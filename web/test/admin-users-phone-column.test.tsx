import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { ReactNode } from "react";

import { createUserColumns, userColumnOptions, type UserColumnKey } from "@/pages/admin/users/users-columns";
import type { AdminUser } from "@/services/api/auth";

const allColumns = new Set<UserColumnKey>(userColumnOptions.map((option) => option.key));

function adminUser(phone?: string): AdminUser {
    return {
        id: "user-1",
        uuid: "8f6b6d64-0000-4000-8000-000000000001",
        username: "member",
        displayName: "Member",
        role: "user",
        status: "active",
        createdAt: "2026-11-01T00:00:00Z",
        updatedAt: "2026-11-01T00:00:00Z",
        availableMicrocredits: 0,
        reservedMicrocredits: 0,
        phone,
    };
}

function phoneColumn(visibleColumns: Set<UserColumnKey> = allColumns) {
    const columns = createUserColumns({
        visibleColumns,
        groups: [],
        onView: () => {},
        onEdit: () => {},
        onAdjustCredits: () => {},
        onToggleStatus: async () => {},
    });
    return columns.find((column) => column.key === "phone");
}

function renderPhoneCell(phone?: string) {
    const column = phoneColumn();
    if (!column || typeof column.render !== "function") throw new Error("phone column is not rendered");
    const value = column.render(phone, adminUser(phone), 0) as ReactNode;
    return renderToStaticMarkup(<>{value}</>);
}

describe("admin users phone column", () => {
    test("is listed right after email and keeps the table column conventions", () => {
        const keys = userColumnOptions.map((option) => option.key);
        expect(keys.indexOf("phone")).toBe(keys.indexOf("email") + 1);
        expect(userColumnOptions.find((option) => option.key === "phone")?.label).toBe("手机号");

        const column = phoneColumn();
        expect(column?.title).toBe("手机号");
        expect(column?.width).toBe(130);
        expect(column?.ellipsis).toBe(true);
    });

    test("renders the masked phone returned by the admin list", () => {
        const html = renderPhoneCell("138****8000");
        expect(html).toContain("138****8000");
        expect(html).toContain("tabular-nums");
    });

    test("renders an em dash for users without a phone number", () => {
        for (const empty of [undefined, ""]) {
            const html = renderPhoneCell(empty);
            expect(html).toContain("—");
            expect(html).not.toContain("tabular-nums");
        }
    });

    test("can be hidden through the existing column preferences", () => {
        const withoutPhone = new Set<UserColumnKey>([...allColumns].filter((key) => key !== "phone"));
        expect(phoneColumn(withoutPhone)).toBeUndefined();
    });
});
