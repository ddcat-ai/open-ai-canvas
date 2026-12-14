import { http } from "./request";
import type { CreationMode } from "@/lib/creation-mode";

export type StudioEntry = {
    id: string;
    label: string;
    category: string;
    note: string;
    guidance: string;
    tags?: readonly string[];
    featuredFor?: readonly string[];
    coverLayout?: "single";
    disabled?: boolean;
};
export type StudioSlot = "product" | "character" | "reference";
export type StudioSkillEntry = StudioEntry & { mode: CreationMode; seed: string; slots: readonly StudioSlot[] };
export type StudioCatalog = { creatives: StudioEntry[]; skills: StudioSkillEntry[]; hooks: StudioEntry[]; styles: StudioEntry[] };

export const getStudioCatalog = () => http.get<{ catalog: StudioCatalog }>("/studio/catalog");
