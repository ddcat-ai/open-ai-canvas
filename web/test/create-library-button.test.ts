import { describe, expect, test } from "bun:test";
import { zhCN as createZh } from "../src/i18n/messages/areas/create/zh-CN";
import { zhCN as libraryZh } from "../src/i18n/messages/areas/library/zh-CN";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { removeCreationAttachment } from "../src/pages/create/creation-assets";
import { moduleGroupSource } from "./helpers/module-group-source";

function compactSource(source: string) {
    return source.replace(/\s+/g, " ").trim();
}

function readCreateSource() {
    return readFileSync(resolve(import.meta.dir, "../src/pages/create/index.tsx"), "utf8");
}

function readCreateWorkspaceSource() {
    return moduleGroupSource("pages/create/creation-workspace.tsx");
}

describe("creation library button", () => {
    test("keeps library selection in the reference area instead of the bottom dock", () => {
        const source = readCreateWorkspaceSource();
        const dockStart = source.indexOf('<footer className="creation-chat-dock creation-jimeng-dock">');
        const dockEnd = source.indexOf("</footer>", dockStart);

        expect(dockStart).toBeGreaterThanOrEqual(0);
        expect(dockEnd).toBeGreaterThan(dockStart);
        const dockSource = compactSource(source.slice(dockStart, dockEnd));
        const modePickerIndex = dockSource.indexOf("<CreationModeDropdown");

        expect(modePickerIndex).toBeGreaterThanOrEqual(0);
        expect(source).not.toContain("creation-composer-mode-row");
        expect(dockSource).not.toContain('aria-label="打开素材库选择参考内容"');
        expect(dockSource).not.toContain('aria-label="从本机上传附件"');
        expect(source).toContain("onOpenLibrary={props.onOpenLibrary}");
        expect(source).toContain("<CreationReferenceSlotZone");
        expect(compactSource(source)).toContain('showSelectedPrice={false} showOptionPrices hideTriggerGroup variant="creation"');
        expect(source).toContain("creation-jimeng-cost");
    });

    test("uploads from the library without adding a reference before confirmation", () => {
        const source = readCreateSource();
        const pickerSource = readFileSync(resolve(import.meta.dir, "../src/components/assets/asset-library-picker-modal.tsx"), "utf8");
        const uploadStart = source.indexOf("const uploadLibraryAssets = async");
        const uploadEnd = source.indexOf("const handleLibrarySelect", uploadStart);

        expect(uploadStart).toBeGreaterThanOrEqual(0);
        expect(uploadEnd).toBeGreaterThan(uploadStart);
        expect(source.slice(uploadStart, uploadEnd)).not.toContain("setAttachments");
        expect(source).toContain("onUpload: uploadLibraryAssets");
        expect(source).not.toContain("onUpload={() => fileInputRef.current?.click()}");
        expect(source).toContain('t("create.page.uploadHintImage")');
        expect(createZh.page.uploadHintImage).toContain("上传后保存到素材库");
        expect(pickerSource).toContain('t("library.picker.uploadingHint")');
        expect(libraryZh.picker.uploadingHint).toBe("保存完成后会自动选中");
        expect(source).toContain('t("create.page.uploadSucceeded", { count: assetIds.length })');
        expect(createZh.page.uploadSucceeded).toContain("个素材已上传到素材库并自动选中");
    });

    test("视频创作使用同名模型组的全部参考能力开放素材入口", () => {
        const source = readCreateSource();
        const workspace = readCreateWorkspaceSource();

        expect(source).toContain('modelGroupReferenceLimits(config, preferredModel || selectedModel, "video")');
        expect(source).toContain("reconcileCreationAttachmentLimits(attachments, mentionReferences, videoReferenceLimits)");
        expect(workspace).toContain('props.mode !== "video" || props.maxReferences > 0');
        expect(workspace).not.toContain('props.videoProfile.operations.includes("image_to_video")');
    });

    test("previews prompt reference images without removing them", () => {
        const createSource = readCreateWorkspaceSource();
        const canvasSource = moduleGroupSource("components/canvas/canvas-node-prompt-panel.tsx");

        expect(createSource).toContain('className="creation-user-message-attachments"');
        expect(createSource).toContain('setPreviewType(kind === "video" ? "video" : "image")');
        expect(createSource).toContain("<CreationMediaPreviewModal url={previewUrl} type={previewType}");
        expect(canvasSource).toContain("canPreview ? setImagePreview(reference) : onInsert(reference)");
        expect(canvasSource).toContain("<AntImage");
        expect(canvasSource).toContain("onClick={() => onInsert(reference)}");
    });

    test("参考内容叠卡浮层支持左侧分类筛选、单条删除与一键清空", () => {
        const source = readCreateWorkspaceSource();
        const slots = readFileSync(resolve(import.meta.dir, "../src/pages/create/creation-jimeng-slots.tsx"), "utf8");

        expect(slots).toContain("creation-jm-stack-popover");
        expect(slots).toContain("creation-jm-stack-sidebar");
        expect(slots).toContain("creation-jm-stack-grid");
        expect(slots).toContain("onRemoveAttachment(item.id)");
        expect(slots).toContain("onClearAttachments()");
        expect(slots).toContain("VideoReferenceModePicker");
        expect(source).toContain("onReferenceFilesDrop=");
        expect(source).toContain("CanvasPromptOptimizerDrawer");
        expect(source).toContain("promptOptimizerOpen");
        expect(source).toContain("provider={props.promptOptimizerProvider}");
    });

    test("resolves remote asset images from their stable resource key", () => {
        const assets = readFileSync(resolve(import.meta.dir, "../src/pages/create/creation-assets.ts"), "utf8");
        const createSource = readCreateWorkspaceSource();

        expect(assets).toContain("resolveResourceUrl(asset.data.storageKey");
        expect(createSource.replace(/\s+/g, " ")).toContain("<CachedResourceImage storageKey={item.storageKey}");
        expect(createSource).toContain("resolveResourceUrl(item.storageKey, item.previewUrl)");
    });

    test("首个、中间和末尾参考内容都按稳定 id 独立删除并保留顺序", () => {
        const attachments = [
            { id: "first", name: "首个" },
            { id: "middle", name: "中间" },
            { id: "last", name: "末尾" },
        ];

        expect(removeCreationAttachment(attachments, "first").map((item) => item.id)).toEqual(["middle", "last"]);
        expect(removeCreationAttachment(attachments, "middle").map((item) => item.id)).toEqual(["first", "last"]);
        expect(removeCreationAttachment(attachments, "last").map((item) => item.id)).toEqual(["first", "middle"]);
    });

    test("删除按钮阻止事件冒泡，素材库入口职责独立", () => {
        const source = compactSource(readCreateWorkspaceSource());
        const slots = compactSource(readFileSync(resolve(import.meta.dir, "../src/pages/create/creation-jimeng-slots.tsx"), "utf8"));

        expect(slots).toContain("event.stopPropagation();");
        expect(slots).toContain("onRemoveAttachment(");
        expect(slots).toContain('onOpenLibrary("any")');
        expect(source).not.toContain("onClick={() => props.fileInputRef.current?.click()}");
    });
});

describe("creation homepage default mode", () => {
    test("opens the empty homepage on image generation instead of video", () => {
        const source = readCreateSource();
        expect(source).toContain("import { defaultCreationMode, modeLabels,");
        expect(source).toContain("initialComposerPreferences.mode || defaultCreationMode");
        expect(source).toContain("saved.mode || defaultCreationMode");
        expect(source).not.toContain('mode || "video"');
    });
});

describe("creation thread chrome", () => {
    test("docks the conversation toolbar into the workspace top bar and keeps a compact thread composer", () => {
        const workspace = readCreateWorkspaceSource();
        const topBar = readFileSync(resolve(import.meta.dir, "../src/components/layout/workspace-top-bar.tsx"), "utf8");
        const product = readFileSync(resolve(import.meta.dir, "../src/styles/workspace-product.css"), "utf8");

        expect(workspace).toContain("useWorkspaceTopBarMount");
        expect(workspace).toContain("createPortal(toolbar, mount)");
        expect(topBar).toContain("WorkspaceTopBarExtensionSlot");
        expect(product).toContain(".creation-chat-dock .creation-mode-tabs");
        expect(product).not.toContain("creation-composer-mode-row");
    });

    test("parameter popovers use the user surface without a hairline stroke", () => {
        const css = readFileSync(resolve(import.meta.dir, "../src/pages/create/creation-product.css"), "utf8");

        expect(css).toContain(".creation-control-popover .ant-popover-inner");
        expect(css).toContain("background: var(--user-surface-raised) !important");
        expect(css).toContain("border: 0 !important");
        expect(css).toContain("--border: transparent");
        expect(css).toContain(".creation-choice-grid button.is-selected");
        expect(css).toContain("background: var(--user-control-pressed) !important");
    });
});
