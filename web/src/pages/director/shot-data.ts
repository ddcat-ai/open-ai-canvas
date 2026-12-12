type ShotField = {
    kind: "visual" | "voice" | "detail";
    label: string;
    prefix: string;
    text: string;
    suffix: string;
};

export type DirectorShot = {
    time: string;
    heading: string;
    fields: ShotField[];
};

export type DirectorScript = { intro: string; shots: DirectorShot[] };

// 只认行首的时间段，避免把台词末尾标注的发声窗口拆成下一个镜头。
const heading = /^[ \t#*【\[（(•-]*(?:(?:第[一二三四五六七八九十\d]+)?(?:分镜|镜头|镜|段落|时间段|时间)(?:[ \t]*[一二三四五六七八九十\d]+(?=[ \t:：、｜|（(【\[]))?[ \t:：、｜|（(【\[]*)?/;
const range = /(\d{1,3}(?:[.:]\d+)?)[ \t]*(?:秒|s)?[ \t]*(?:[-–—~～－]+|至|到)[ \t]*(\d{1,3}(?:[.:]\d+)?)(?:[ \t]*(?:秒|s)|(?=[ \t）)\]】*]|$))/;
const timeMarker = new RegExp(heading.source + range.source + /[ \t）)\]】*:：｜|]*(?:\r?\n)?/.source, "gim");
const fieldMarker = /^[ \t*•·-]*([\u4e00-\u9fff][^：:\r\n]{0,24}?)[ \t*]*[:：][ \t*]*/gm;

function shotField(prefix: string, label: string, body: string): ShotField {
    const kind = /^(台词|对白|旁白|口播|配音|解说|对话|文案|画外音)/.test(label) ? "voice" : /^(画面|动作|人物动作|主体动作|镜头内容|场景描述|拍摄内容|表演)/.test(label) ? "visual" : "detail";
    const text = body.trimEnd();
    return { kind, label, prefix, text, suffix: body.slice(text.length) };
}

function parseFields(body: string): ShotField[] {
    const markers = Array.from(body.matchAll(fieldMarker));
    const fields = markers.map((marker, i) => shotField(marker[0], marker[1], body.slice(marker.index + marker[0].length, markers[i + 1]?.index)));
    // 未识别的脚本仍可逐段编辑，保留原有换行、标点和未命名的内容。
    if (!fields.some((field) => field.kind !== "detail")) return [shotField("", "画面与台词", body)];
    const lead = body.slice(0, markers[0].index);
    if (lead.trim()) fields.unshift(shotField("", "画面", lead));
    else fields[0].prefix = lead + fields[0].prefix;
    return fields;
}

export function parseDirectorScript(script: string): DirectorScript {
    const markers = Array.from(script.matchAll(timeMarker));
    return {
        intro: script.slice(0, markers[0]?.index),
        shots: markers.map((marker, i) => ({
            time: marker[1] + " – " + marker[2] + (marker[2].includes(":") ? "" : " 秒"),
            heading: marker[0],
            fields: parseFields(script.slice(marker.index + marker[0].length, markers[i + 1]?.index)),
        })),
    };
}

function shotText(shot: DirectorShot) {
    return shot.heading + shot.fields.map((field) => field.prefix + field.text + field.suffix).join("");
}

export function serializeDirectorScript(data: DirectorScript) {
    const parts = [data.intro, ...data.shots.map(shotText)];
    return parts.map((part, i) => (part && i < parts.length - 1 && !/[\r\n]$/.test(part) ? part + "\n" : part)).join("");
}

export function shotImageNumbers(shot: DirectorShot): number[] {
    return [...new Set(Array.from(shotText(shot).matchAll(/@图片(\d+)/g), (match) => Number(match[1])))];
}
