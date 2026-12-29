import { DEFAULT_CLASSIC_SKIN } from "@/lib/skin-themes";
import { registerThemePack } from "../registry";
import "./theme.css";
import "./shell.css";
import "./home.css";
import "./composer.css";
import "./tools.css";

const { tokens } = DEFAULT_CLASSIC_SKIN;
const skin = {
    id: "clear-studio",
    name: "轻透工作台",
    description: "中性明暗色板、居中创作区与紧凑工具卡片",
    locked: true,
    tokens: {
        ...tokens,
        light: { ...tokens.light, canvas: "#f1f2f3", surface: "#ffffff", text: "#19191c", textMuted: "#595960", controlFocus: "#007fc4" },
        dark: { ...tokens.dark, canvas: "#111111", surface: "#1c1c1e", text: "#f5f5f7", textMuted: "#b5b5bd", controlFocus: "#39b6ff" },
    },
};

registerThemePack({ id: skin.id, name: skin.name, skin, homeLayout: "studio" });
