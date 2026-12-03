import { decodeNovelText } from "@/lib/canvas/canvas-document";
import { sourceChars, type NovelAnalysis } from "./novel-parse";

type Sheet = { title: string; text: string };

function splitStoryboardEpisodes(source: string): Sheet[] {
    // 表内带引号的跨行对白可能刚好写着“第 N 集”，只有记录之间的标题才分集。
    const sheets: Sheet[] = [];
    let title = "第 1 集",
        quoted = false;
    let lines: string[] = [];
    const flush = () => {
        const text = lines.join("\n").trim();
        if (text) sheets.push({ title, text });
        lines = [];
    };
    for (const line of source.split(/\r?\n/)) {
        if (!quoted && /^\s*第\s*[\d一二三四五六七八九十百零〇]+\s*集(?:\s*[:：·—-]\s*[^,\t|]+|\s+[^,\t|]+)?\s*$/.test(line)) {
            flush();
            title = line.trim();
            continue;
        }
        lines.push(line);
        if (/[,\t]/.test(line) || quoted) for (const match of line.matchAll(/"+/g)) if (match[0].length % 2) quoted = !quoted;
    }
    flush();
    return sheets;
}

export function analyzeStoryboardImport(source: string): NovelAnalysis {
    let sheets: Sheet[];
    if (source.startsWith('{"storyboardSheets":')) {
        try {
            const value: unknown = JSON.parse(source).storyboardSheets;
            if (!Array.isArray(value) || !value.every((sheet) => typeof sheet?.text === "string" && typeof sheet?.title === "string")) throw new Error();
            sheets = value;
        } catch {
            return { chapters: [], words: 0, removedNoiseLines: 0, issues: [{ kind: "empty", message: "工作表格式无效，请重新选择 Excel 文件" }] };
        }
    } else {
        sheets = splitStoryboardEpisodes(source);
    }
    const chapters = sheets.map((sheet) => ({ ...sheet, words: sourceChars(sheet.text) }));
    return { chapters, issues: [], words: chapters.reduce((sum, chapter) => sum + chapter.words, 0), removedNoiseLines: 0 };
}

export async function readDramaSourceFile(file: File, singleEpisode = false) {
    const buffer = await file.arrayBuffer();
    if (!/\.xlsx$/i.test(file.name)) return decodeNovelText(buffer);
    const { unzipSync, strFromU8 } = await import("fflate");
    const entries = unzipSync(new Uint8Array(buffer), { filter: (entry) => /^xl\/(?:workbook\.xml|_rels\/workbook\.xml\.rels|styles\.xml|sharedStrings\.xml|worksheets\/[^/]+\.xml)$/.test(entry.name) });
    const xml = (path: string) => {
        if (!entries[path]) throw new Error(`Excel 缺少工作簿数据 ${path}`);
        const doc = new DOMParser().parseFromString(strFromU8(entries[path]), "application/xml");
        if (doc.querySelector("parsererror")) throw new Error("Excel 表格格式无效");
        return doc;
    };
    const strings = entries["xl/sharedStrings.xml"] ? [...xml("xl/sharedStrings.xml").querySelectorAll("si")].map((node) => [...node.querySelectorAll("t")].map((item) => item.textContent).join("")) : [];
    const styles = entries["xl/styles.xml"] ? xml("xl/styles.xml") : null;
    const formats = new Map(Array.from(styles?.querySelectorAll("numFmt") || [], (node) => [node.getAttribute("numFmtId"), node.getAttribute("formatCode")]));
    const xf = Array.from(styles?.querySelectorAll("cellXfs > xf") || [], (node) => formats.get(node.getAttribute("numFmtId")));
    const paths = new Map([...xml("xl/_rels/workbook.xml.rels").querySelectorAll("Relationship")].map((r) => [r.getAttribute("Id"), r.getAttribute("Target")]));
    const sheets: Sheet[] = [];
    for (const sheet of xml("xl/workbook.xml").querySelectorAll("sheet")) {
        const path = paths.get(sheet.getAttribute("r:id"));
        if (!path) throw new Error("Excel 工作表缺少内容路径");
        const rows: string[][] = [];
        for (const row of xml(path.startsWith("/") ? path.slice(1) : `xl/${path}`).querySelectorAll("sheetData > row")) {
            const cells: string[] = [];
            for (const cell of row.querySelectorAll("c")) {
                const column = cell.getAttribute("r")?.match(/^[A-Z]+/)?.[0];
                const pos = column ? [...column].reduce((v, c) => v * 26 + c.charCodeAt(0) - 64, 0) - 1 : cells.length;
                const raw = cell.querySelector("v")?.textContent ?? "";
                const type = cell.getAttribute("t");
                const format = xf[Number(cell.getAttribute("s"))];
                cells[pos] = type === "s" ? strings[Number(raw)] : type === "inlineStr" ? [...cell.querySelectorAll("is t")].map((t) => t.textContent).join("") : format && /^0+$/.test(format) && /^\d+$/.test(raw) ? raw.padStart(format.length, "0") : raw;
            }
            if (cells.some((v) => v !== "")) rows.push(cells);
        }
        if (!rows.length) continue;
        const columns = rows.reduce((n, row) => Math.max(n, row.length), 0);
        const text = rows.map((row) => Array.from({ length: columns }, (_, i) => `"${(row[i] || "").replaceAll('"', '""')}"`).join(",")).join("\n");
        sheets.push({ title: sheet.getAttribute("name") || `第 ${sheets.length + 1} 集`, text });
    }
    if (!sheets.length) throw new Error("工作簿没有分镜行");
    if (singleEpisode && sheets.length !== 1) throw new Error("追加单集时请选用只有一张分镜表的工作簿，多表文件可以从新建作品导入");
    return singleEpisode ? sheets[0].text : JSON.stringify({ storyboardSheets: sheets });
}
