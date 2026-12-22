import type { Position } from "@/types/canvas";

export type CanvasNodeRect = {
    position: Position;
    width: number;
    height: number;
};

type Rect = { left: number; top: number; right: number; bottom: number };

const PASTE_PLACEMENT_GAP = 24;
const PASTE_PLACEMENT_MAX_CANDIDATES = 8192;

function rectsOverlap(a: Rect, b: Rect) {
    return a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;
}

/**
 * 粘贴落点：整组包围盒左上角对齐 anchor（鼠标处/右键处），组内相对位置不变。
 * anchor 处与已有节点重叠时就近找空位：先试右边，再试下边，再试右下，
 * 之后按圈层向右/向下继续扫描（右两格、下两格、右下组合……），
 * 直到与所有已有节点完全不重叠且留 24px 间距。
 * 候选坐标由已有节点的右/下边缘 + 间距（及左/上边缘 - 组尺寸 - 间距）推导，
 * 保证贴边最小错开，而不是按整组尺寸整格跳。
 * 返回相对剪贴板原始坐标的偏移。
 */
export function resolveCanvasPasteOffset(pastedNodes: CanvasNodeRect[], existingNodes: CanvasNodeRect[], anchor: Position): Position {
    const bounds = pastedNodes.reduce(
        (current, node) => ({
            left: Math.min(current.left, node.position.x),
            top: Math.min(current.top, node.position.y),
            right: Math.max(current.right, node.position.x + node.width),
            bottom: Math.max(current.bottom, node.position.y + node.height),
        }),
        { left: Infinity, top: Infinity, right: -Infinity, bottom: -Infinity },
    );
    const groupWidth = bounds.right - bounds.left;
    const groupHeight = bounds.bottom - bounds.top;
    const existingRects: Rect[] = existingNodes.map((node) => ({
        left: node.position.x,
        top: node.position.y,
        right: node.position.x + node.width,
        bottom: node.position.y + node.height,
    }));

    // candidate 为整组包围盒左上角的目标位置；requireGap 时与已有节点至少留间距。
    const isFree = (candidate: Position, requireGap: boolean) => {
        const dx = candidate.x - bounds.left;
        const dy = candidate.y - bounds.top;
        return pastedNodes.every((node) => {
            const rect: Rect = {
                left: node.position.x + dx,
                top: node.position.y + dy,
                right: node.position.x + dx + node.width,
                bottom: node.position.y + dy + node.height,
            };
            return existingRects.every((existing) => {
                const obstacle = requireGap
                    ? {
                          left: existing.left - PASTE_PLACEMENT_GAP,
                          top: existing.top - PASTE_PLACEMENT_GAP,
                          right: existing.right + PASTE_PLACEMENT_GAP,
                          bottom: existing.bottom + PASTE_PLACEMENT_GAP,
                      }
                    : existing;
                return !rectsOverlap(rect, obstacle);
            });
        });
    };

    // 鼠标处本身不重叠就直接放（仅边缘相接/间距不足不挪，尊重鼠标位置）。
    if (isFree(anchor, false)) {
        return { x: anchor.x - bounds.left, y: anchor.y - bounds.top };
    }

    const candidateXs = new Set<number>([anchor.x]);
    const candidateYs = new Set<number>([anchor.y]);
    for (const existing of existingRects) {
        candidateXs.add(existing.right + PASTE_PLACEMENT_GAP);
        candidateXs.add(existing.left - groupWidth - PASTE_PLACEMENT_GAP);
        candidateYs.add(existing.bottom + PASTE_PLACEMENT_GAP);
        candidateYs.add(existing.top - groupHeight - PASTE_PLACEMENT_GAP);
    }
    // 只往右/下找空位；排序后下标即列/行号。
    const xs = [...candidateXs].filter((x) => x >= anchor.x).sort((a, b) => a - b);
    const ys = [...candidateYs].filter((y) => y >= anchor.y).sort((a, b) => a - b);

    const candidates: { x: number; y: number; col: number; row: number }[] = [];
    for (let col = 0; col < xs.length; col += 1) {
        for (let row = 0; row < ys.length; row += 1) {
            if (col === 0 && row === 0) continue;
            candidates.push({ x: xs[col], y: ys[row], col, row });
        }
    }
    // 圈层扫描：右(1,0) → 下(0,1) → 右下(1,1) → 右两格(2,0) → 下两格(0,2) → …
    candidates.sort((a, b) => {
        const ringDiff = Math.max(a.col, a.row) - Math.max(b.col, b.row);
        if (ringDiff !== 0) return ringDiff;
        const sumDiff = a.col + a.row - (b.col + b.row);
        if (sumDiff !== 0) return sumDiff;
        return a.row - b.row || a.col - b.col;
    });

    for (const candidate of candidates.slice(0, PASTE_PLACEMENT_MAX_CANDIDATES)) {
        if (isFree(candidate, true)) {
            return { x: candidate.x - bounds.left, y: candidate.y - bounds.top };
        }
    }

    // 兜底：放到所有已有节点最右侧之外，同高，必然不重叠。
    const fallbackX = Math.max(anchor.x, ...existingRects.map((existing) => existing.right + PASTE_PLACEMENT_GAP));
    return { x: fallbackX - bounds.left, y: anchor.y - bounds.top };
}
