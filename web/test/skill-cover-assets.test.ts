import { expect, test } from "bun:test";
import { readFile } from "node:fs/promises";

test("the builtin skill catalog references images shipped by the web application", async () => {
    const catalogUrl = new URL("../../backend/builtin/curated/covers.json", import.meta.url);
    const covers: Record<string, string> = JSON.parse(await readFile(catalogUrl, "utf8"));
    for (const [skillId, cover] of Object.entries(covers)) {
        const image = await readFile(new URL(`../public${cover}`, import.meta.url));
        expect(image.length, skillId).toBeGreaterThan(12);
        if (cover.endsWith(".webp")) {
            expect(image.toString("ascii", 0, 4), skillId).toBe("RIFF");
            expect(image.toString("ascii", 8, 12), skillId).toBe("WEBP");
            expect(image.readUInt32LE(4) + 8, skillId).toBe(image.length);
        }
    }
});
