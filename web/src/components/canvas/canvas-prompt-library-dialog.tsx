import { Modal } from "antd";
import { Library } from "lucide-react";

import type { CanvasPromptPreset } from "@/lib/prompts";
import { PromptLibraryBrowser, type PromptLibraryItem } from "@/components/prompt-library/prompt-library-browser";
import "./canvas-prompt-library.css";

/**
 * 画布内的提示词库入口。
 * 复用首页同一个 PromptLibraryBrowser，保证分类、标签和卡片样式不漂移。
 */
export function CanvasPromptLibraryDialog({ open, onClose, onSelect }: { open: boolean; onClose: () => void; onSelect: (preset: CanvasPromptPreset) => void }) {
    const usePrompt = (item: PromptLibraryItem, category: { name: string; license: string }) => {
        onSelect({
            id: `library:${item.id}`,
            name: item.title,
            description: `${category.name || "提示词库"} · ${category.license || "公开许可"}`,
            prompt: item.prompt,
            modes: ["text", "image", "video"],
            source: "library",
        });
        onClose();
    };

    return (
        <Modal
            open={open}
            onCancel={onClose}
            footer={null}
            width="min(1180px, calc(100vw - 24px))"
            centered
            destroyOnHidden
            title={
                <span className="flex items-center gap-2">
                    <Library className="size-4" />
                    提示词库
                </span>
            }
            className="canvas-prompt-library-modal"
            styles={{ body: { padding: 0 } }}
        >
            <PromptLibraryBrowser mode="modal" onUse={usePrompt} />
        </Modal>
    );
}
