import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

describe("create page workspace theme", () => {
    test("uses one wallpaper behind the sidebar and stage, with frosting confined to the sidebar", () => {
        const shell = readFileSync(resolve(import.meta.dir, "../src/components/layout/app-top-nav.tsx"), "utf8");
        const css = readFileSync(resolve(import.meta.dir, "../src/styles/workspace-product.css"), "utf8");
        expect(shell.match(/<WorkspaceBackground\b/g)).toHaveLength(1);
        expect(shell).toMatch(/app-workspace-main-row[\s\S]*<WorkspaceBackground visible=\{showGlobalTopBar\}[\s\S]*<aside[\s\S]*app-workspace-stage/);
        expect(css).toMatch(/\.workspace-background-media ~ \.app-workspace-sidebar\s*\{[^}]*backdrop-filter: blur\(/);
        expect(css).toMatch(/\.workspace-background-media ~ \.app-workspace-stage\s*\{[^}]*background-color: transparent/);
    });

    test("keeps one transparent top bar on creation and the other workspace routes", () => {
        const styles = readFileSync(resolve(import.meta.dir, "../src/styles/globals.css"), "utf8");
        const productStyles = readFileSync(resolve(import.meta.dir, "../src/styles/workspace-product.css"), "utf8");
        const creationStyles = readFileSync(resolve(import.meta.dir, "../src/pages/create/creation-product.css"), "utf8");

        const rules = [...[styles, productStyles, creationStyles].join("\n").matchAll(/\.app-workspace-topbar\s*\{([^}]+)\}/g)].map((match) => match[1]);
        const surfaces = rules.filter((rule) => /\b(background|border-bottom|backdrop-filter|box-shadow)\s*:/.test(rule));
        expect(surfaces).toHaveLength(1);
        expect(surfaces[0]).toContain("background: transparent;");
        expect(surfaces[0]).toContain("border: 0;");
        expect(surfaces[0]).toContain("backdrop-filter: none;");
        expect(surfaces[0]).toContain("box-shadow: none;");
    });

    test("fades only the light creation page's image and video wallpaper without blurring it", () => {
        const css = readFileSync(resolve(import.meta.dir, "../src/pages/create/creation-product.css"), "utf8");
        const scope = "html:not(.dark) .is-creation-workspace .app-workspace-main-row:has(> .workspace-background-media > :is(img, video))";
        const wallpaper = css.split(scope)[1]?.match(/& > \.workspace-background-media\s*\{([^}]+)\}/)?.[1];

        expect(wallpaper).toContain("mask-image:");
        expect(wallpaper).not.toContain("blur(");
    });
});
