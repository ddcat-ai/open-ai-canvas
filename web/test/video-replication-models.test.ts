import { expect, test } from "bun:test";
import { recommended, visionModelOptions } from "../src/pages/admin/video-replication-models";
import type { ModelCatalogResponse, PublicChannelModel } from "../src/services/api/logical-models";

function model(id: string, maxImages: number, maxVideos: number, protocol = "custom-video-understanding"): PublicChannelModel {
    return { id, modelKey: id, displayName: id, icon: "", capability: "text", protocol, available: true, priceTiers: [], pricingMode: "token", priceLabel: "", capabilityConfig: { text: { references: { maxImages, maxVideos } } } };
}

function catalog(models: PublicChannelModel[]): ModelCatalogResponse {
    return { source: "system", models: [], channels: [{ id: "system", name: "", displayName: "", models }] };
}

test("视频理解模型必须同时支持图片和视频，禁用项说明缺少的能力", () => {
    const options = visionModelOptions(catalog([model("image-only", 20, 0), model("video-only", 0, 3), model("neither", 0, 0), model("both", 1, 1)]));
    const byId = new Map(options.map((option) => [option.value, option]));
    expect(byId.get("channel:image-only")).toMatchObject({ disabled: true });
    expect(byId.get("channel:image-only")?.reason).toContain("未配置视频输入");
    expect(byId.get("channel:video-only")).toMatchObject({ disabled: true });
    expect(byId.get("channel:video-only")?.reason).toContain("未配置图片输入");
    expect(byId.get("channel:neither")?.reason).toContain("未配置视频输入");
    expect(byId.get("channel:neither")?.reason).toContain("未配置图片输入");
    expect(options[0]).toMatchObject({ value: "channel:both", pickerValue: "system::both", disabled: false });
    expect(recommended(options)?.value).toBe("channel:both");
});

test("前端按声明能力展示候选，不限制可由后台配置的协议", () => {
    const models = [model("custom", 1, 1), model("chat", 1, 1, "chat-completion"), model("unavailable", 1, 1), model("image", 1, 1)];
    models[2].available = false;
    models[3].capability = "image";
    const options = visionModelOptions(catalog(models));
    expect(options.map((option) => option.value)).toEqual(["channel:custom", "channel:chat"]);
    expect(options.every((option) => option.disabled === false)).toBe(true);
});
