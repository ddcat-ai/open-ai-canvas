import type { MessageInstance } from "antd/es/message/interface";

import { navigateToSettings, type SettingsSection } from "@/lib/settings-navigation";

/**
 * 缺模型配置时只提示、不自动跳转：用户点「去添加模型」才去设置页，留在画布不打断创作。
 */
export function notifyMissingModelConfig(message: MessageInstance, options?: { text?: string; section?: SettingsSection }) {
    message.warning({
        key: "missing-model-config",
        duration: 6,
        content: (
            <span className="inline-flex items-center gap-3">
                <span>{options?.text ?? "当前没有可用模型"}</span>
                <button
                    type="button"
                    className="shrink-0 cursor-pointer font-medium text-blue-600 underline-offset-2 hover:underline dark:text-blue-400"
                    onClick={() => {
                        message.destroy("missing-model-config");
                        navigateToSettings({ section: options?.section, continueCreation: true });
                    }}
                >
                    去添加模型
                </button>
            </span>
        ),
    });
}
