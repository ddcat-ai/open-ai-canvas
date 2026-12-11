import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { isCloudCanvasEditor, isLocalShopCanvasEditor, isSpatialWorkbenchPath } from "../src/lib/workspace-routes";

const router = readFileSync(new URL("../src/router.tsx", import.meta.url), "utf8");
const start = router.indexOf('path: "/shop",');
const end = router.indexOf('path: "/ecommerce",', start);
const shop = router.slice(start, end);

describe("ecommerce canvas route isolation", () => {
    test("both local and server-backed commerce projects inherit auth and the commerce feature gate", () => {
        expect(start).toBeGreaterThan(-1);
        expect(end).toBeGreaterThan(start);
        expect(shop).toMatch(/<RequireAuth>\s*<RequireFeature feature="ecommerceEnabled">\s*<Outlet\s*\/>/);
        expect(shop).toMatch(/index: true, element: deferred\(<ShopPage \/>\)/);
        expect(shop).toMatch(/path: "canvas", element: deferred\(<ShopCanvasHomePage \/>\)/);
        expect(shop).toMatch(/path: "canvas\/:projectId", element: deferred\(<ShopCanvasPage \/>\)/);
        expect(shop).toMatch(/path: "canvas\/cloud", element: deferred\(<CanvasPage \/>\)/);
        expect(shop).toMatch(/path: "canvas\/cloud\/:id", element: deferred\(<CanvasProjectPage \/>, <CanvasRefreshShell \/>\)/);
        expect(shop).toMatch(/path: "\*", element: deferred\(<ShopPage \/>\)/);
    });

    test("canvas lists retain navigation; local and cloud editors have distinct full-screen shells", () => {
        for (const path of ["/canvas", "/shop", "/shop/canvas", "/shop/canvas/cloud", "/shop/canvas/cloud/"]) {
            expect(isCloudCanvasEditor(path)).toBe(false);
            expect(isLocalShopCanvasEditor(path)).toBe(false);
            expect(isSpatialWorkbenchPath(path)).toBe(true);
        }
        for (const path of ["/canvas/p1", "/teams/t1/canvas/p2", "/shop/canvas/cloud/p3"]) {
            expect(isCloudCanvasEditor(path)).toBe(true);
            expect(isLocalShopCanvasEditor(path)).toBe(false);
            expect(isSpatialWorkbenchPath(path)).toBe(false);
        }
        expect(isCloudCanvasEditor("/shop/canvas/local-project")).toBe(false);
        expect(isLocalShopCanvasEditor("/shop/canvas/local-project")).toBe(true);
        expect(isSpatialWorkbenchPath("/shop/canvas/local-project")).toBe(false);
    });

    test("keeps the original creative home, canvas and administration shell", () => {
        expect(router).toMatch(/path: "\/", element: deferred\(<CreatePage \/>\)/);
        expect(router).toMatch(/path: "\/create", element: deferred\(<CreatePage \/>\)/);
        expect(router).toMatch(/path: "\/canvas\/:id",\s*element: \(\s*<RequireAuth>\s*<CanvasProjectPage\s*\/>/);
        expect(router).toMatch(/path: "\/admin",\s*element: <RequireAuth>\{deferred\(<AdminPage \/>\)\}<\/RequireAuth>/);
        expect(router).toContain('path: "ecommerce/workflows"');
        expect(router).toContain('path: "template-reviews"');
    });
});
