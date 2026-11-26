import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { catalogIdOf, type CreationInspiration } from "@/lib/inspirations/catalog";
import { InspirationCover } from "./inspiration-detail-modal";

export function InspirationSpotlight({ items, onOpen }: { items: CreationInspiration[]; onOpen: (item: CreationInspiration) => void }) {
    const [selected, setSelected] = useState("");
    const index = Math.max(
        0,
        items.findIndex((item) => catalogIdOf(item) === selected),
    );
    const item = items[index];
    if (!item) return null;

    const advance = (step: number) => setSelected(catalogIdOf(items[(index + step + items.length) % items.length]));
    return (
        <article className="inspiration-spotlight" aria-label="精选灵感">
            <button type="button" className="inspiration-spotlight-open" aria-label={`查看精选灵感：${item.title}`} aria-haspopup="dialog" onClick={() => onOpen(item)}>
                <InspirationCover key={item.image} image={item.image} />
                <span className="inspiration-spotlight-copy">
                    <span className="inspiration-spotlight-kicker">精选灵感</span>
                    <strong>{item.title}</strong>
                    <span className="inspiration-spotlight-summary">{item.description}</span>
                </span>
            </button>
            {items.length > 1 && (
                <div className="inspiration-spotlight-controls">
                    <button type="button" aria-label="上一个精选灵感" onClick={() => advance(-1)}>
                        <ChevronLeft aria-hidden />
                    </button>
                    <span aria-live="polite" aria-atomic="true" aria-label={`第 ${index + 1} 个，共 ${items.length} 个`}>
                        {index + 1} / {items.length}
                    </span>
                    <button type="button" aria-label="下一个精选灵感" onClick={() => advance(1)}>
                        <ChevronRight aria-hidden />
                    </button>
                </div>
            )}
        </article>
    );
}

export function InspirationGallery({ children }: { children: ReactNode }) {
    const ref = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        const gallery = ref.current!;
        const cards = Array.from(gallery.children) as HTMLElement[];
        // DOM 保持推荐顺序。按实际卡高排到当前最短列，图片解码或侧栏收合后重新排布。
        const arrange = () => {
            const style = getComputedStyle(gallery);
            const columns = Number(style.getPropertyValue("--gallery-columns"));
            const gap = parseFloat(style.columnGap);
            const width = (gallery.clientWidth - gap * (columns - 1)) / columns;
            if (width <= 0) return;
            gallery.dataset.packed = "";
            const bottoms = Array<number>(columns).fill(0);
            const heights = cards.map((card) => card.getBoundingClientRect().height);
            cards.forEach((card, index) => {
                const column = bottoms.indexOf(Math.min(...bottoms));
                const top = bottoms[column];
                card.style.insetInlineStart = `${column * (width + gap)}px`;
                card.style.top = `${top}px`;
                bottoms[column] = top + heights[index] + gap;
                if (column === 0 && card.classList.contains("inspiration-spotlight") && columns > 1) bottoms[1] = bottoms[0];
            });
            gallery.style.height = `${Math.max(...bottoms) - gap}px`;
        };
        arrange();
        const observer = new ResizeObserver(arrange);
        observer.observe(gallery);
        cards.forEach((card) => observer.observe(card));
        return () => observer.disconnect();
    }, [children]);
    return (
        <div className="inspiration-gallery" ref={ref}>
            {children}
        </div>
    );
}
