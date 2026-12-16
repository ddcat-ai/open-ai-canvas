import { useLayoutEffect, useRef, type ClipboardEvent as ReactClipboardEvent, type PointerEvent as ReactPointerEvent } from "react";

import { getActiveUserScope } from "@/lib/user-scope";
import { importCommerceImageTransfer, mightContainCommerceImage, readCommerceImageTransfer, type CommerceImageTransfer } from "@/pages/ecommerce/image-transfer";

type MediaKind = "image" | "video" | "audio";
export type PasteTarget = {
    kind: MediaKind;
    label: string;
    addFiles: (files: File[]) => unknown;
    addImageResources?: (images: Array<{ resourceId: string; name: string }>) => void;
    room?: number;
    blocked?: string;
};
type PasteOptions = {
    targets: Record<string, PasteTarget>;
    defaults: Partial<Record<MediaKind, string>>;
    identity: string;
    pageFallback?: boolean;
    disabled?: boolean;
    warn: (text: string) => void;
};

const mediaMimeByExtension: Record<string, string> = {
    png: "image/png",
    jpg: "image/jpeg",
    jpeg: "image/jpeg",
    webp: "image/webp",
    gif: "image/gif",
    bmp: "image/bmp",
    avif: "image/avif",
    mp4: "video/mp4",
    mov: "video/quicktime",
    webm: "video/webm",
    mp3: "audio/mpeg",
    wav: "audio/wav",
    m4a: "audio/mp4",
    aac: "audio/aac",
    ogg: "audio/ogg",
    flac: "audio/flac",
};

function fileKind(file: File): MediaKind | undefined {
    for (const kind of ["image", "video", "audio"] as const) if (file.type.startsWith(kind + "/")) return kind;
}

function clipboardFile(file: File): File {
    if (file.type && file.type !== "application/octet-stream") return file;
    const type = mediaMimeByExtension[file.name.split(".").pop()?.toLowerCase() || ""];
    return type ? new File([file], file.name, { type, lastModified: file.lastModified }) : file;
}

function imageAddress(transfer: CommerceImageTransfer, explicit: boolean, data: DataTransfer) {
    if (transfer.resourceId) return true;
    if (!transfer.url) return false;
    if (/^data:image\//i.test(transfer.url) || /<img[\s>]/i.test(data.getData("text/html"))) return true;
    if (!explicit) return false;
    const extension = new URL(transfer.url).pathname.split(".").pop()?.toLowerCase() || "";
    return mediaMimeByExtension[extension]?.startsWith("image/") || /\/resources\/[\w-]+\/file$/.test(new URL(transfer.url).pathname);
}

export function useMaterialPaste(options: PasteOptions) {
    const root = useRef<HTMLDivElement>(null);
    const hovered = useRef<HTMLElement | null>(null);
    const current = useRef(options);
    const pending = useRef(false);
    useLayoutEffect(() => {
        current.current = options;
    });

    const handle = (event: ClipboardEvent | DragEvent, explicit: string | undefined) => {
        const dropping = "dataTransfer" in event;
        const data = dropping ? event.dataTransfer : event.clipboardData;
        const config = current.current;
        if (!data || event.defaultPrevented || config.disabled) return;
        const requested = explicit ? config.targets[explicit] : undefined;
        const nativeFiles = Array.from(data.files || []);
        // Windows browsers may expose the same clipboard bitmap in both files and items.
        const transfer = nativeFiles.length ? { files: nativeFiles } : readCommerceImageTransfer(data);
        const files = transfer.files.map(clipboardFile);
        // Hover is a hint when pasting. A deliberate single-kind drop must match its slot.
        const zone = root.current?.closest("[data-material-drop-zone]");
        const kindsInBatch = new Set(files.map(fileKind).filter(Boolean));
        const mixed = zone && kindsInBatch.size > 1;
        const mismatchedPaste = zone && !dropping && files.length && requested && !kindsInBatch.has(requested.kind);
        const exact = mixed || mismatchedPaste ? undefined : requested;
        const editing = event.target instanceof Element && event.target.closest('input, textarea, [contenteditable="true"]');
        const imageSource = !files.length && !(zone && editing && !dropping && data.getData("text/plain")) &&
            imageAddress(transfer, dropping || exact?.kind === "image", data);
        if (!files.length && !imageSource) return;
        event.preventDefault();
        event.stopPropagation();
        if (pending.current) {
            config.warn("正在添加素材，请稍候");
            return;
        }

        const targetFor = (kind: MediaKind) => (mixed && requested?.kind === kind ? requested : exact) || config.targets[config.defaults[kind] || ""];
        const scope = getActiveUserScope();
        const isCurrent = () => !current.current.disabled && root.current?.isConnected && scope === getActiveUserScope() && current.current.identity === config.identity;
        const available = (target?: PasteTarget) => {
            if (target?.blocked) config.warn(target.blocked);
            else if (target?.room === 0) config.warn(`${target.label}已满，请先移除素材`);
            else return Boolean(target);
            return false;
        };

        pending.current = true;
        void (async () => {
            if (imageSource) {
                const target = targetFor("image");
                if (!target || target.kind !== "image" || !target.addImageResources) {
                    config.warn(exact ? `${exact.label}需要${exact.kind === "video" ? "视频" : "音频"}` : "当前没有可添加图片的素材框");
                    return;
                }
                if (!available(target)) return;
                const result = await importCommerceImageTransfer(transfer, "primary", { maxReferences: target.room });
                if (!isCurrent()) return;
                target.addImageResources(result.references.map((image) => ({ resourceId: image.resourceId, name: image.name || target.label })));
                if (result.errors.length) config.warn(result.errors[0]);
                return;
            }
            const kinds = exact ? [exact.kind] : (["image", "video", "audio"] as const);
            let matched = 0;
            for (const kind of kinds) {
                const matching = files.filter((file) => fileKind(file) === kind);
                if (!matching.length) continue;
                matched += matching.length;
                const target = targetFor(kind);
                if (!target) {
                    config.warn("当前页面没有对应类型的素材框");
                    continue;
                }
                if (!isCurrent() || !available(target)) continue;
                if (kind === "video" && matching.length > 1) config.warn("参考视频只能添加一个，已选取第一个文件");
                await target.addFiles(matching);
            }
            if (matched < files.length) config.warn(exact ? `请选择适用于${exact.label}的文件` : "仅支持图片、视频和音频文件");
        })()
            .catch((error) => {
                if (isCurrent()) config.warn(error instanceof Error ? error.message : "添加素材失败，请重试");
            })
            .finally(() => {
                pending.current = false;
            });
    };

    useLayoutEffect(() => {
        const zone = root.current?.closest<HTMLElement>("[data-material-drop-zone]");
        const onPagePaste = (event: ClipboardEvent) => {
            const target = event.target;
            if (!(target instanceof Element) || root.current?.contains(target) || !root.current?.getClientRects().length || document.querySelector('[role="dialog"][aria-modal="true"]')) return;
            if (target.closest('input, textarea, [contenteditable="true"]')) return;
            const slot = hovered.current?.isConnected ? hovered.current.dataset.materialPaste : undefined;
            if (slot || ((zone || target === document.body) && current.current.pageFallback)) handle(event, slot);
        };
        document.addEventListener("paste", onPagePaste);
        let active: HTMLElement | null = null;
        const highlight = (next: HTMLElement | null) => {
            if (next === active) return;
            active?.removeAttribute("data-drop-active");
            active = next;
            active?.setAttribute("data-drop-active", "");
        };
        const onDrag = (event: DragEvent) => {
            const data = event.dataTransfer;
            if (event.type === "drop") highlight(null);
            if (!data || event.defaultPrevented || !mightContainCommerceImage(data) || !root.current?.getClientRects().length) return;
            const slot = event.target instanceof Element ? event.target.closest<HTMLElement>("[data-material-paste]") : null;
            const blocked = current.current.disabled || document.querySelector('[role="dialog"][aria-modal="true"]');
            if (event.type === "dragover") {
                event.preventDefault();
                data.dropEffect = blocked ? "none" : "copy";
                highlight(blocked ? null : slot || root.current);
            } else {
                if (!blocked) handle(event, slot?.dataset.materialPaste);
                // Never let the browser navigate away from a draft on a file drop.
                if (data.types.includes("Files") || data.types.includes("text/uri-list")) event.preventDefault();
            }
        };
        const leave = (event: DragEvent) => {
            if (!(event.relatedTarget instanceof Node) || !zone?.contains(event.relatedTarget)) highlight(null);
        };
        zone?.addEventListener("dragover", onDrag);
        zone?.addEventListener("dragleave", leave);
        zone?.addEventListener("drop", onDrag);
        return () => {
            document.removeEventListener("paste", onPagePaste);
            zone?.removeEventListener("dragover", onDrag);
            zone?.removeEventListener("dragleave", leave);
            zone?.removeEventListener("drop", onDrag);
            highlight(null);
        };
    }, []);

    return {
        ref: root,
        onPointerOver(event: ReactPointerEvent<HTMLDivElement>) {
            hovered.current = (event.target as Element).closest<HTMLElement>("[data-material-paste]");
        },
        onPointerLeave() {
            hovered.current = null;
        },
        onPasteCapture(event: ReactClipboardEvent<HTMLDivElement>) {
            const target = event.target as Element;
            if (!root.current?.contains(target)) return;
            const slot = target.closest<HTMLElement>("[data-material-paste]")?.dataset.materialPaste || (hovered.current?.isConnected ? hovered.current.dataset.materialPaste : undefined);
            handle(event.nativeEvent, slot);
            if (event.nativeEvent.defaultPrevented) {
                event.preventDefault();
                event.stopPropagation();
            }
        },
    };
}
