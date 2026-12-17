export function clipHotwords(value: string) {
    const terms = value
        .split(/[,，、;；\n]/u)
        .map((term) => term.trim().replace(/\s+/gu, " "))
        .filter(Boolean);
    return [...new Set(terms)];
}

export function clipHotwordError(terms: string[]) {
    if (terms.length > 20) return "每个视频最多填写 20 个热词。";
    for (const term of terms) {
        if (!/[\p{L}\p{Nd}]/u.test(term)) return "热词需包含文字或数字。";
        if (Array.from(term).some((char) => char.charCodeAt(0) > 127)) {
            if (Array.from(term).length > 15) return "中文或中英混合热词最多 15 个字符。";
        } else if (term.length > 80 || term.split(" ").length > 7) {
            return "纯英文热词最多 7 个单词、80 个字符。";
        }
    }
    return "";
}

// Candidates stay in the draft until the user confirms them. Never send the full script as vocabulary.
export function suggestClipHotwords(reference: string) {
    const terms = new Set<string>();
    const candidates = /【([^【】\n]+)】|(?:品牌|品名|商品名|型号|系列|规格)\s*[:：]\s*([^，、。；！？,;!【\n]+)|\b[A-Za-z][A-Za-z0-9-]*\d[A-Za-z0-9-]*(?:\.[A-Za-z0-9-]+)*|\b\d+(?:\.\d+)?(?:毫升|千克|厘米|毫米|英寸|[a-zA-Z]+)/gu;
    for (const match of reference.matchAll(candidates)) {
        const term = (match[1] ?? match[2] ?? match[0]).trim().replace(/\s+/gu, " ");
        if (term && !clipHotwordError([term])) terms.add(term);
        if (terms.size === 20) break;
    }
    return [...terms];
}
