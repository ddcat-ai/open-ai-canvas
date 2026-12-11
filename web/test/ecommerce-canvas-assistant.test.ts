import { expect, test } from "bun:test";
import { isShopWorkspacePath } from "../src/lib/workspace-routes";
import { useShopAgentStore } from "../src/pages/shop/shop-agent-store";

test("only the shop workspace uses ecommerce navigation", () => {
    for (const path of ["/shop", "/shop/image", "/shop/detail", "/shop/canvas", "/shop/canvas/cloud/project-1", "/shop/video", "/shop/script"]) expect(isShopWorkspacePath(path)).toBe(true);
    for (const path of ["/", "/create", "/ecommerce", "/canvas/project-1", "/shopping", "/admin/ecommerce/workflows"]) expect(isShopWorkspacePath(path)).toBe(false);
});

test("closing ecommerce assistant preserves its prepared prompt", () => {
    useShopAgentStore.getState().prepare("为这款产品策划主图");
    expect(useShopAgentStore.getState().open).toBe(true);
    useShopAgentStore.getState().setOpen(false);
    expect(useShopAgentStore.getState().prompt).toBe("为这款产品策划主图");
    useShopAgentStore.setState({ open: false, prompt: "" });
});
