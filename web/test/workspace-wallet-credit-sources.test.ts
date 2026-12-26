import { describe, expect, test } from "bun:test";
import { resolveGeneralCreditSources, totalAvailableMicrocredits, totalReservedMicrocredits, type CreditAccount } from "@/services/api/wallet";

const baseAccount: CreditAccount = {
    userId: "user-1",
    availableMicrocredits: 1_500_000,
    reservedMicrocredits: 300_000,
    giftAvailableMicrocredits: 500_000,
    giftReservedMicrocredits: 100_000,
    topupAvailableMicrocredits: 700_000,
    topupReservedMicrocredits: 150_000,
    legacyAvailableMicrocredits: 300_000,
    legacyReservedMicrocredits: 50_000,
    imageAvailableMicrocredits: 200_000,
    imageReservedMicrocredits: 20_000,
    videoAvailableMicrocredits: 400_000,
    videoReservedMicrocredits: 40_000,
    version: 1,
    createdAt: "2026-12-22T00:00:00Z",
    updatedAt: "2026-12-22T00:00:00Z",
};

describe("general credit source breakdown", () => {
    test("returns ready breakdown when gift + topup + legacy match general totals", () => {
        const result = resolveGeneralCreditSources(baseAccount);
        expect(result).toEqual({
            status: "ready",
            giftAvailableMicrocredits: 500_000,
            giftReservedMicrocredits: 100_000,
            topupAvailableMicrocredits: 700_000,
            topupReservedMicrocredits: 150_000,
            legacyAvailableMicrocredits: 300_000,
            legacyReservedMicrocredits: 50_000,
        });
    });

    test("supports zero values without treating them as missing", () => {
        const zeroAccount: CreditAccount = {
            ...baseAccount,
            availableMicrocredits: 0,
            reservedMicrocredits: 0,
            giftAvailableMicrocredits: 0,
            giftReservedMicrocredits: 0,
            topupAvailableMicrocredits: 0,
            topupReservedMicrocredits: 0,
            legacyAvailableMicrocredits: 0,
            legacyReservedMicrocredits: 0,
        };
        const result = resolveGeneralCreditSources(zeroAccount);
        expect(result.status).toBe("ready");
    });

    test("does not double-count image/video restricted pools in totals", () => {
        expect(totalAvailableMicrocredits(baseAccount)).toBe(2_100_000);
        expect(totalReservedMicrocredits(baseAccount)).toBe(360_000);
    });

    test("returns unavailable(missing) when legacy or source bucket fields are omitted", () => {
        const legacyPayload: CreditAccount = {
            userId: "user-1",
            availableMicrocredits: 1_000_000,
            reservedMicrocredits: 0,
            version: 1,
            createdAt: "2026-12-22T00:00:00Z",
            updatedAt: "2026-12-22T00:00:00Z",
        };
        expect(resolveGeneralCreditSources(legacyPayload)).toEqual({ status: "unavailable", reason: "missing" });
        expect(resolveGeneralCreditSources(null)).toEqual({ status: "unavailable", reason: "missing" });
    });

    test("returns unavailable(mismatch) when bucket sums do not conserve general totals", () => {
        expect(resolveGeneralCreditSources({ ...baseAccount, legacyAvailableMicrocredits: 1 })).toEqual({ status: "unavailable", reason: "mismatch" });
        expect(resolveGeneralCreditSources({ ...baseAccount, giftReservedMicrocredits: 1 })).toEqual({ status: "unavailable", reason: "mismatch" });
    });
});
