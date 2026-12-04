// Browser timeouts overflow after ~24.8 days. Recheck long windows in chunks.
export function schedulePriceRefresh(instant: string | undefined, refresh: () => void) {
    const at = Date.parse(instant || "");
    if (!Number.isFinite(at)) return () => {};
    let timer: ReturnType<typeof setTimeout>;
    const schedule = () => {
        const remaining = at - Date.now();
        timer = setTimeout(remaining > 2_147_483_647 ? schedule : refresh, Math.min(2_147_483_647, Math.max(50, remaining + 50)));
    };
    schedule();
    return () => clearTimeout(timer);
}
