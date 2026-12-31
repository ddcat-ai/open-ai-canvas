import { describe, expect, it } from "bun:test";

import { validateSpreadsheetFile } from "@/pages/projects/studio/asset-spreadsheet-import-modal";

describe("validateSpreadsheetFile", () => {
    it("accepts non-empty .xlsx files within 50 MB", () => {
        const file = new File([new Uint8Array(128)], "characters.xlsx", {
            type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
        });
        expect(validateSpreadsheetFile(file)).toBe("");
    });

    it("rejects non-xlsx extensions and empty files", () => {
        const csv = new File(["a,b"], "characters.csv", { type: "text/csv" });
        expect(validateSpreadsheetFile(csv)).toContain(".xlsx");
        const empty = new File([], "empty.xlsx");
        expect(validateSpreadsheetFile(empty)).toContain("50 MB");
    });
});
