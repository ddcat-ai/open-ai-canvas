import type { Plugin } from "vite";
import { loadInspirationFiles } from "../scripts/inspiration-content.mjs";

export function inspirationContent(webDir: string): Plugin {
    return {
        name: "canvas-inspiration-content",
        async configureServer(server) {
            const files: Record<string, Uint8Array> = await loadInspirationFiles(webDir);
            server.middlewares.use((request, response, next) => {
                const path = (request.url ?? "").split("?", 1)[0];
                if (!/^\/(?:inspirations|inspiration-thumbs)\/.+/.test(path)) return next();
                const name = path.slice(1);
                if (!Object.hasOwn(files, name)) {
                    response.statusCode = 404;
                    return response.end();
                }
                if (request.method !== "HEAD" && request.method !== "GET") {
                    response.statusCode = 405;
                    response.setHeader("Allow", "GET, HEAD");
                    return response.end();
                }
                const bytes = files[name];
                response.setHeader("Content-Type", name.endsWith(".webp") ? "image/webp" : name.endsWith(".json") ? "application/json; charset=utf-8" : "text/plain; charset=utf-8");
                response.setHeader("Cache-Control", "no-cache");
                response.setHeader("Content-Length", bytes.byteLength);
                response.end(request.method === "HEAD" ? undefined : bytes);
            });
        },
        async generateBundle() {
            if (process.env.CANVAS_PACKAGED_INSPIRATIONS === "1") return;
            const files = await loadInspirationFiles(webDir);
            for (const [fileName, source] of Object.entries(files)) this.emitFile({ type: "asset", fileName, source });
        },
    };
}
