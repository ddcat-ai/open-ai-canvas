import { App } from "antd";

import { PromptLibraryBrowser, type PromptLibraryItem } from "@/components/prompt-library/prompt-library-browser";

export default function PromptLibraryPage() {
    const { message } = App.useApp();
    const usePrompt = async (item: PromptLibraryItem) => {
        try {
            await navigator.clipboard.writeText(item.prompt);
            message.success("提示词已复制");
        } catch {
            message.error("复制失败，请手动选择文本");
        }
    };
    return (
        <div className="h-full min-h-0 overflow-hidden bg-background text-foreground">
            <PromptLibraryBrowser onUse={(item) => void usePrompt(item)} />
        </div>
    );
}
