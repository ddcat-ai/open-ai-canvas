import { useCallback, useEffect, useState } from "react";
import { identifyReplicationProduct, type ReplicationProductInput } from "@/services/api/video-replication";

type Status = "idle" | "pending" | "recognized" | "manual" | "unclear" | "failed";
type Field = { key?: string; value: string; status: Status };

function restored(value: string, edited = false): Field {
    return { value, status: value || edited ? "manual" : "idle" };
}

// Keep each name bound to its own media. The key uses the actual clip and boxes,
// so a late response for an earlier selection cannot enter a new submission.
export function useProductIdentification(owner: string, input: ReplicationProductInput | null, initial: string, edited = false, enabled = true) {
    const request = input ? JSON.stringify(input) : "";
    const key = JSON.stringify([owner, request]);
    const [field, setField] = useState<Field>(() => ({ ...restored(initial, edited), key }));
    // Restore both the media and its name in the same render, including history
    // edits. Never expose the previous resource's name even for a single render.
    if (field.key !== key) setField(field.key === undefined ? { ...field, key } : { value: "", key, status: "idle" });
    const restore = useCallback((value: string, edited = false) => setField(restored(value, edited)), []);
    const pending = Boolean(enabled && owner && request && (field.status === "idle" || field.status === "pending"));
    const limit = input?.kind === "source" ? 10 : 60;
    useEffect(() => {
        if (!pending) return;
        const controller = new AbortController();
        const timer = window.setTimeout(async () => {
            let result: Field;
            try {
                const data = await identifyReplicationProduct(JSON.parse(request), controller.signal);
                const value = Array.from(data.name?.trim() || "")
                    .slice(0, limit)
                    .join("");
                result = { value, key, status: value ? "recognized" : "unclear" };
            } catch {
                result = { key, status: "failed", value: "" };
            }
            if (!controller.signal.aborted) setField((current) => (current === field ? result : current));
        }, 250);
        return () => {
            clearTimeout(timer);
            controller.abort();
        };
    }, [field, key, limit, pending, request]);
    const change = useCallback((value: string) => setField({ key, value, status: "manual" }), [key]);
    return {
        visible: Boolean(request && enabled && owner),
        value: field.value,
        status: pending ? ("pending" as const) : field.status,
        pending,
        cleared: field.status === "manual" && !field.value,
        restore,
        change,
        retry: () => setField({ key, value: "", status: "pending" }),
    };
}

export type ProductIdentificationField = ReturnType<typeof useProductIdentification>;
