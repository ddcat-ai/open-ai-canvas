# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS inspiration-installer
ARG TARGETOS
ARG TARGETARCH
COPY docker/inspiration-release/main.go docker/inspiration-release/update.go /src/
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /out/canvas-inspiration-store /src/main.go /src/update.go

# 部署档位生成阶段：把 deploy/profiles/<档位>.json 生成为编译期常量表。
# 单独开一个阶段是因为 web-build 用的是 bun 镜像，没有 Go 工具链。
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS deploy-profile

ARG CANVAS_DEPLOY_PROFILE=full

WORKDIR /src
# backend/go.mod 含本地 replace（github.com/casdoor/go-sms-sender => ./third_party/go-sms-sender），
# 加载模块图时就要读到该目录的 go.mod，缺了会报 "reading third_party/.../go.mod: no such file or directory"。
COPY backend/go.mod backend/go.sum ./backend/
COPY backend/third_party ./backend/third_party
COPY backend/cmd/deploy-profile ./backend/cmd/deploy-profile
# 生成器要读执行体事实（候选清单 + 默认执行体），这两个仓内包是它的直接依赖：
# internal/agent/runtime 依赖 internal/agent/contract，两者都只用标准库，不引入外部模块。
# 少了这份拷贝，离线构建会把仓内包当外部模块去解析 ⇒ 报 "module lookup disabled by GOPROXY=off"。
COPY backend/internal/agent/runtime ./backend/internal/agent/runtime
COPY backend/internal/agent/contract ./backend/internal/agent/contract
COPY deploy/profiles ./deploy/profiles
# 生成器读插件清单拿「哪些插件、哪些能力、哪些依赖边」——清单是唯一事实源，必须整份拷进来。
# 少了这份拷贝 ⇒ 生成器报「读取插件清单目录失败」（backend/Dockerfile 里对应的那一行是同样的意思）。
COPY deploy/plugins ./deploy/plugins
# 生成器只用标准库 + 上面两个仓内包，GOPROXY=off 保证构建期不联网、不漂移。
RUN --mount=type=cache,target=/root/.cache/go-build mkdir -p /src/backend/internal/app /src/web/src/lib \
    && cd /src/backend \
    && GOPROXY=off go run ./cmd/deploy-profile -profile "$CANVAS_DEPLOY_PROFILE"

# 构建 Vite 前端产物。
FROM --platform=$BUILDPLATFORM oven/bun:1.3.9 AS web-build

WORKDIR /app/web
COPY web/package.json web/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile --cache-dir=/root/.bun/install/cache
COPY VERSION /app/VERSION
COPY CHANGELOG.md /app/CHANGELOG.md
COPY README.md /app/README.md
COPY assets /app/assets
COPY web ./
# 档位产物必须覆盖在 COPY web ./ 之后：否则会被仓库里入库的 full 产物覆盖回去。
COPY --from=deploy-profile /src/web/src/lib/deploy-modules.generated.ts /app/web/src/lib/deploy-modules.generated.ts
COPY backend/internal/ecommerceagent/platform_knowledge.json /app/backend/internal/ecommerceagent/platform_knowledge.json
COPY backend/internal/app/appearance_theme_packs.json /app/backend/internal/app/appearance_theme_packs.json
COPY backend/internal/app/agent_workspace_pages.json /app/backend/internal/app/agent_workspace_pages.json
COPY backend/internal/app/video_model_presets.json /app/backend/internal/app/video_model_presets.json
ARG VITE_TLDRAW_LICENSE_KEY
ARG BUILD_VERSION
ARG BUILD_COMMIT=unknown
ARG BUILD_TIME=unknown
ENV VITE_TLDRAW_LICENSE_KEY=${VITE_TLDRAW_LICENSE_KEY}
ENV CANVAS_BUILD_VERSION=${BUILD_VERSION}
ENV CANVAS_BUILD_COMMIT=${BUILD_COMMIT}
ENV CANVAS_BUILD_TIME=${BUILD_TIME}
# 生产镜像只构建云端工作台前端；Agent Runtime 在后端 Worker 中运行。
RUN CANVAS_PACKAGED_INSPIRATIONS=1 bun --bun ./node_modules/vite/bin/vite.js build
RUN bun scripts/inspiration-content.mjs prepare --package /opt/canvas-inspiration-content/inspiration-content-v1.zip \
    && cd /opt/canvas-inspiration-content && sha256sum inspiration-content-v1.zip > SHA256SUMS

# 运行镜像：nginx 托管静态前端，并在 Compose 中把 /api 转发到后端服务。
FROM nginx:1.27-alpine

ARG INSPIRATION_CONTENT_REPOSITORY=ddcat-ai/open-ai-canvas
RUN printf '%s\n' "$INSPIRATION_CONTENT_REPOSITORY" > /opt/canvas-inspiration-repository
COPY --from=web-build /app/web/dist /opt/canvas-release
COPY --from=web-build /opt/canvas-inspiration-content /opt/canvas-inspiration-content
COPY --from=inspiration-installer /out/canvas-inspiration-store /usr/local/bin/canvas-inspiration-store
COPY --chmod=755 docker/canvas-web-entrypoint.sh /usr/local/bin/canvas-web-entrypoint
COPY --chmod=755 docker/canvas-inspiration-update.sh /usr/local/bin/canvas-inspiration-update
COPY nginx.conf /etc/nginx/conf.d/default.conf

ENTRYPOINT ["/usr/local/bin/canvas-web-entrypoint"]

EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:3000/ >/dev/null || exit 1
