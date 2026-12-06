import { dirname, resolve } from "node:path";
import { readFileSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

import { startupChunks } from "./build/startup-chunks";
import { resilientPreload } from "./build/resilient-preload";
import { inspirationContent } from "./build/inspiration-content";

const webDir = dirname(fileURLToPath(import.meta.url));
const appVersion = process.env.CANVAS_BUILD_VERSION?.trim() || readFileSync(resolve(webDir, "../VERSION"), "utf8").trim();
const buildCommit = process.env.CANVAS_BUILD_COMMIT?.trim() || process.env.VITE_BUILD_COMMIT?.trim() || "unknown";
const buildTime = process.env.CANVAS_BUILD_TIME?.trim() || process.env.VITE_BUILD_TIME?.trim() || "unknown";
const appChangelog = readFileSync(resolve(webDir, "../CHANGELOG.md"), "utf8");
const apiProxyTarget = process.env.VITE_API_PROXY_TARGET?.trim() || "http://127.0.0.1:8080";

function customInspirationContent(): Plugin {
    const catalogs = /^\/inspirations\/(?:banana-quicker|gpt-image2-freestyle)\.json$/;
    const thumbnails = /^\/inspiration-thumbs\/(?:banana-quicker|gpt-image2-freestyle)\/[\w.-]+\.webp$/;
    return {
        name: "canvas-custom-inspiration-content",
        configureServer(server) {
            // The upstream content plugin intercepts both URL prefixes before Vite serves public files.
            server.middlewares.use(async (request, response, next) => {
                const path = (request.url ?? "").split("?", 1)[0];
                const isCatalog = catalogs.test(path);
                if (!isCatalog && !thumbnails.test(path)) return next();
                if (request.method !== "HEAD" && request.method !== "GET") {
                    response.statusCode = 405;
                    response.setHeader("Allow", "GET, HEAD");
                    return response.end();
                }
                try {
                    const bytes = await readFile(resolve(webDir, "public", path.slice(1)));
                    response.setHeader("Content-Type", isCatalog ? "application/json; charset=utf-8" : "image/webp");
                    response.setHeader("Cache-Control", "no-cache");
                    response.setHeader("Content-Length", bytes.byteLength);
                    response.end(request.method === "HEAD" ? undefined : bytes);
                } catch (error) {
                    if ((error as NodeJS.ErrnoException).code !== "ENOENT") return next(error);
                    response.statusCode = 404;
                    response.end();
                }
            });
        },
    };
}

export default defineConfig({
    plugins: [react(), resilientPreload(), startupChunks(), customInspirationContent(), inspirationContent(webDir)],
    worker: { format: "es" },
    define: {
        __APP_VERSION__: JSON.stringify(appVersion),
        __APP_CHANGELOG__: JSON.stringify(appChangelog),
        "import.meta.env.VITE_APP_VERSION": JSON.stringify(appVersion),
        "import.meta.env.VITE_BUILD_COMMIT": JSON.stringify(buildCommit),
        "import.meta.env.VITE_BUILD_TIME": JSON.stringify(buildTime),
    },
    server: {
        proxy: {
            "/api": {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
                ws: true,
            },
            "/oauth/linuxdo/callback": {
                target: apiProxyTarget,
                changeOrigin: true,
                xfwd: true,
            },
        },
    },
    resolve: {
        // Modal and Drawer must share the same focus-lock registry.
        dedupe: ["@rc-component/util"],
        alias: {
            "@": resolve(webDir, "src"),
        },
    },
    build: {
        rolldownOptions: {
            output: {
                strictExecutionOrder: true,
                codeSplitting: {
                    // Keep route-level lazy imports isolated. Recursively merging dependencies
                    // pulls unrelated pages into the initial modulepreload graph.
                    includeDependenciesRecursively: false,
                    minSize: 40 * 1024,
                    groups: [
                        {
                            // Shared interop helpers must not be emitted into a route entry:
                            // AntD would import that entry back and execute its bootstrap early.
                            name: "vendor-babel-runtime",
                            minSize: 0,
                            test: /node_modules[\\/]@babel[\\/]runtime[\\/]/,
                            priority: 40,
                        },
                        {
                            name: "vendor-react",
                            test: /node_modules[\\/](?:react(?:-dom|-router|-router-dom)?|scheduler|zustand|use-sync-external-store|@tanstack[\\/](?:query-core|react-query))[\\/]/,
                            priority: 30,
                        },
                        {
                            name: "vendor-icons",
                            test: /node_modules[\\/](?:lucide-react|@ant-design[\\/]icons)[\\/]/,
                            priority: 20,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 48 * 1024,
                        },
                        {
                            name: "vendor-antd",
                            test: /node_modules[\\/](?:antd|@ant-design|@rc-component|rc-[^\\/]+|dayjs)[\\/]/,
                            priority: 10,
                            entriesAware: true,
                            entriesAwareMergeThreshold: 80 * 1024,
                        },
                    ],
                },
            },
        },
    },
});
