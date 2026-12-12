import { builtinWorkbenchCover, builtinWorkbenchCoverUrl } from "@/lib/workbench-covers";
import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";

import { SceneGlyph } from "./workbench-composer";

export function WorkbenchTemplateCover({ tool, kind }: { tool: WorkbenchTool | null; kind: WorkbenchKind }) {
    const cover = builtinWorkbenchCover(tool ? tool.builtinCoverKey : `free-${kind}`);
    if (!cover || tool?.coverResourceId) {
        const url = tool?.coverUrl || tool?.iconUrl;
        return url ? <img src={url} alt="" loading="lazy" /> : <SceneGlyph tool={tool} kind={kind} size="lg" />;
    }

    return (
        <>
            <img src={builtinWorkbenchCoverUrl(cover.key)} alt="" loading="lazy" decoding="async" />
            {cover.prompt ? <span className={`wb-cover-prompt is-${kind}`}>{cover.prompt}</span> : null}
            <span className="wb-cover-caption">
                <span>{cover.from}</span>
                <span aria-hidden>→</span>
                <span>{cover.to}</span>
            </span>
        </>
    );
}
