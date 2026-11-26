import Papa from "papaparse";
import type { PlazaCandidateInput } from "@/services/api/plaza";

// 两种表都由本机 LibTV 采集工具导出。项目编号与快照编号按原字符串传递。
const columnNames = {
    sourceId: ["作品编号"],
    title: ["作品名称"],
    author: ["原作者", "原作者（原站署名）"],
    sourceUrl: ["LibTV 原作页", "原作链接"],
    coverUrl: ["封面地址", "封面地址（原站）"],
    mediaUrl: ["成片地址", "成片地址（原站）"],
    projectUuid: ["项目编号"],
    snapshotId: ["快照编号"],
};

export function parsePlazaCandidateCsv(text: string): PlazaCandidateInput[] {
    const parsed = Papa.parse<Record<string, string>>(text, { header: true, skipEmptyLines: "greedy", transformHeader: (name) => name.trim() });
    if (parsed.errors.length) {
        const error = parsed.errors[0];
        throw new Error(`CSV 格式错误${error.row === undefined ? "" : `（数据行 ${error.row + 1}）`}：${error.message}`);
    }
    const fields = parsed.meta.fields || [];
    const columns = Object.fromEntries(Object.entries(columnNames).map(([key, aliases]) => [key, aliases.find((label) => fields.includes(label))])) as Record<keyof typeof columnNames, string | undefined>;
    const required = ["sourceId", "title", "author", "sourceUrl", "coverUrl", "mediaUrl"] as const;
    const missing = required.filter((key) => !columns[key]);
    if (missing.length) throw new Error(`CSV 缺少列：${missing.map((key) => columnNames[key][0]).join("、")}`);
    if (!parsed.data.length) throw new Error("CSV 中没有作品");
    return parsed.data.map((row, index) => {
        const value = (key: keyof typeof columnNames) => row[columns[key] || ""]?.trim() || "";
        const empty = required.filter((key) => !value(key));
        if (empty.length) throw new Error(`第 ${index + 2} 行缺少${empty.map((key) => columnNames[key][0]).join("、")}`);
        return {
            sourceId: value("sourceId"), title: value("title"), author: value("author"),
            sourceUrl: value("sourceUrl"), coverUrl: value("coverUrl"), mediaUrl: value("mediaUrl"),
            projectUuid: value("projectUuid"), snapshotId: value("snapshotId"),
        };
    });
}
