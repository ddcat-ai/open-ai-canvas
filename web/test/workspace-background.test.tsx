import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { BackgroundMedia, backgroundFor, backgroundPresets } from "@/components/layout/workspace-background";
import type { WorkspaceAppearance } from "@/services/api/workspace-appearance";

const defaults: WorkspaceAppearance = {
    backgroundResourceId: "",
    darkBackgroundResourceId: "",
    backgroundColor: "",
    darkBackgroundColor: "",
    backgroundPresetId: "",
    darkBackgroundPresetId: "",
    backgroundMediaType: "",
    darkBackgroundMediaType: "",
    nightBackgroundDimmed: false,
};

test("each built-in wallpaper has a preview and a bundled media file", async () => {
    expect(backgroundPresets.map((preset) => preset.id)).toEqual(["1", "2", "3", "4", "5", "6", "7"]);
    for (const preset of backgroundPresets) {
        for (const path of [preset.url, preset.poster]) {
            expect(await Bun.file(new URL(`../public${path}`, import.meta.url)).exists()).toBe(true);
        }
    }
});

test("the day default applies to guests and unset accounts without replacing a saved selection", () => {
    expect(backgroundFor(undefined, "light")?.preset?.id).toBe("1");
    expect(backgroundFor(defaults, "light")?.preset?.id).toBe("1");
    expect(backgroundFor(defaults, "dark")).toBeUndefined();
    expect(backgroundFor({ ...defaults, backgroundPresetId: "4" }, "light")?.url).toBe("/backgrounds/skin-4.webp");
    expect(backgroundFor({ ...defaults, backgroundResourceId: "image", backgroundMediaType: "image/png" }, "light")?.preset).toBeUndefined();
});

test("only the selected theme's background is displayed and dimmed", () => {
    const data = { ...defaults, backgroundColor: "#f7f5f0", darkBackgroundPresetId: "2", nightBackgroundDimmed: true };
    expect(backgroundFor(undefined, "dark")).toBeUndefined();
    const light = backgroundFor(data, "light");
    const night = backgroundFor(data, "dark");
    expect(light).toMatchObject({ color: "#f7f5f0", url: "", dim: false });
    expect(night).toMatchObject({ url: "/backgrounds/skin-2.mp4", dim: true });
    const markup = renderToStaticMarkup(<BackgroundMedia value={night} />);
    expect(markup).toContain("<video");
    expect(markup).toContain("muted");
    expect(markup).toContain("loop");
    expect(markup).toContain("skin-2-poster.jpg");
});

test("an uploaded background uses the account resource and its stored media type", () => {
    const data = { ...defaults, backgroundResourceId: "my-image", backgroundMediaType: "image/gif" };
    expect(backgroundFor(data, "light")).toMatchObject({ url: expect.stringMatching(/\/resources\/my-image\/file$/), mime: "image/gif" });
    expect(backgroundFor(data, "dark")).toBeUndefined();
});
