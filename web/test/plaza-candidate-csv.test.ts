import { expect, test } from "bun:test";
import { parsePlazaCandidateCsv } from "../src/pages/admin/plaza/candidate-csv";

test("识别本机试采 CSV 的中文列、带引号的作品名和长快照编号", () => {
    const csv = '\uFEFF作品名称,原作者,LibTV 原作页,封面地址,成片地址,作品编号,项目编号,快照编号\r\n"甲,乙",创作者,https://example.com/work,https://example.com/a,https://example.com/b,abc,p,0001234567890123456789\r\n';
    expect(parsePlazaCandidateCsv(csv)[0]).toMatchObject({ title: "甲,乙", author: "创作者", sourceId: "abc", snapshotId: "0001234567890123456789" });
});

test("从署名核对表读取作品并将授权状态留给人工审核", () => {
    const csv = "作品名称,原作者（原站署名）,原作链接,封面地址（原站）,成片地址（原站）,作品编号,授权核验状态\nA,B,https://example.com/w,https://example.com/i,https://example.com/v,abc,未核验";
    const [item] = parsePlazaCandidateCsv(csv);
    expect(item).toMatchObject({ author: "B", sourceUrl: "https://example.com/w" });
    expect(item).not.toHaveProperty("displayConsent");
});

test("缺少出处或必需列时提供可定位的错误", () => {
    expect(() => parsePlazaCandidateCsv("作品名称,原作者\nA,B")).toThrow("CSV 缺少列");
    expect(() => parsePlazaCandidateCsv("作品名称,原作者,LibTV 原作页,封面地址,成片地址,作品编号\nA,,u,i,v,id")).toThrow("第 2 行缺少原作者");
});
