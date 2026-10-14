import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

function source(path: string) {
    return readFileSync(resolve(import.meta.dir, path), "utf8");
}

describe("workspace changelog visibility", () => {
    test("hides the changelog from homepage account menus while retaining the admin entry", () => {
        const sidebarFooter = source("../src/components/layout/workspace-sidebar-footer.tsx");
        const accountMenu = source("../src/components/layout/workspace-account-menu.tsx");
        const adminShell = source("../src/pages/admin/components/admin-shell.tsx");

        expect(sidebarFooter).not.toContain("AppChangelogButton");
        expect(sidebarFooter).not.toContain("app-changelog-modal");
        expect(accountMenu).not.toContain("AppChangelogButton");
        expect(accountMenu).not.toContain("app-changelog-modal");
        expect(adminShell).toContain("AppChangelogButton");
    });
});
