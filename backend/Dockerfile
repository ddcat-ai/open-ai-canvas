# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS payment-package-build

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY

RUN apk add --no-cache nodejs unzip zip

WORKDIR /src
# 插件只下载实际依赖，不为四个小程序预取整个业务后端的模块图。
COPY backend ./backend
COPY plugin-packages ./plugin-packages
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build set -eu; \
    test -n "$TARGETOS"; \
    test -n "$TARGETARCH"; \
    PAYMENT_PLUGIN_GOOS="$TARGETOS" \
    PAYMENT_PLUGIN_GOARCH="$TARGETARCH" \
    PAYMENT_PLUGIN_CGO_ENABLED=0 \
      ./plugin-packages/build-packages.sh --payments-only; \
    sh ./plugin-packages/verify-payment-packages.sh --compare-build "$TARGETOS" "$TARGETARCH"

FROM alpine:3.22 AS payment-package-smoke

ARG TARGETOS
ARG TARGETARCH
RUN apk add --no-cache unzip
COPY --from=payment-package-build /src/plugin-packages/*.yingce-plugin /src/plugin-packages/verify-payment-packages.sh /app/plugin-packages/
RUN PAYMENT_PLUGIN_SMOKE_TEST=1 \
    sh /app/plugin-packages/verify-payment-packages.sh "$TARGETOS" "$TARGETARCH"

FROM golang:1.25-alpine AS backend-build

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY

RUN apk add --no-cache build-base

WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
# go.mod 含本地 replace（github.com/casdoor/go-sms-sender => ./third_party/go-sms-sender）。
# go mod download 解析依赖时就需要读到该目录的 go.mod，而这行执行时完整源码尚未复制，
# 缺了它会报 "reading third_party/go-sms-sender/go.mod: no such file or directory"。
# 后面 COPY backend ./ 会覆盖为完整源码，这里只为让依赖解析通过。
COPY backend/third_party ./third_party
# 模块保留在普通镜像层中，供后续编译及跨 Runner 的 GHA 层缓存复用。
RUN go mod download
COPY backend ./
COPY VERSION /src/VERSION
ARG BUILD_VERSION
ARG BUILD_COMMIT=unknown
ARG BUILD_TIME=unknown
ARG CANVAS_DEPLOY_PROFILE=full
COPY deploy/profiles /src/deploy/profiles
# 插件清单是模块 key 的唯一事实源：生成器要读它算依赖闭包，少 COPY 这一行构建期就会失败。
COPY deploy/plugins /src/deploy/plugins
# 部署档位常量表必须在 go build 之前生成：后端模块开关是编译期常量，档位在编译时定格。
# 生成器只用标准库，GOPROXY=off 保证构建期不联网、不漂移。
RUN --mount=type=cache,target=/root/.cache/go-build mkdir -p /src/web/src/lib \
    && cd /src/backend \
    && GOPROXY=off go run ./cmd/deploy-profile -profile "$CANVAS_DEPLOY_PROFILE"
RUN --mount=type=cache,target=/root/.cache/go-build set -eu; \
    version="${BUILD_VERSION:-$(tr -d '\r\n' </src/VERSION)}"; \
    ldflags="-s -w -X yingce/backend/internal/buildinfo.Version=${version} -X yingce/backend/internal/buildinfo.Commit=${BUILD_COMMIT} -X yingce/backend/internal/buildinfo.BuildTime=${BUILD_TIME}"; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/yingce-backend ./cmd/server; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/migrate-schema ./cmd/migrate-schema; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/migrate-sqlite-postgres ./cmd/migrate-sqlite-postgres; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/mcp-stdio ./cmd/mcp-stdio

# DSH CLI 的安装单独一个 stage：koffi（dsh-terminal 的原生依赖）在 linux-arm64 **没有预编译产物**
# （@koffi/linux-arm64 未发布），arm64 会退回源码编译 → 需要 cmake 与 C++ 工具链。
# 放在独立 stage 里，构建工具只留在这一层，不进最终镜像（否则多占几百 MB）。
# amd64 走预编译产物，不需要工具链也不会编译。
FROM node:22.19-alpine AS dsh-install

ARG DSH_VERSION=0.2.2-rc.5
RUN apk add --no-cache --virtual .dsh-build-deps build-base cmake python3 \
    && npm install -g --omit=dev "@deepseek-ai/dsh@${DSH_VERSION}" \
    && apk del .dsh-build-deps

# pi 执行进程（上游默认执行体，默认仍是它）：依赖装在独立 stage，最终镜像只带 node_modules 与运行文件。
FROM node:22.19-alpine AS pi-runtime-deps
WORKDIR /app/backend/agent-runtime/pi
COPY backend/agent-runtime/pi/package.json backend/agent-runtime/pi/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts

FROM node:22.19-alpine

# ffmpeg/ffprobe：短剧抽取剧情段视频最后一帧、时间线合成成片与视频播放转码。
RUN apk add --no-cache ca-certificates tzdata wget ffmpeg postgresql17-client \
    && addgroup -S app \
    && adduser -S app -G app

WORKDIR /app
ENV GIN_MODE=release
ENV CANVAS_BACKEND_ADDR=:8080
ENV CANVAS_BACKEND_DATA_DIR=/data

RUN mkdir -p /data && chown -R app:app /data
COPY --from=backend-build /out/yingce-backend /usr/local/bin/yingce-backend
COPY --from=backend-build /out/migrate-schema /usr/local/bin/migrate-schema
COPY --from=backend-build /out/migrate-sqlite-postgres /usr/local/bin/migrate-sqlite-postgres
# MCP 执行桥：DSH 执行形态的工具通道靠它落到影策的工具闸上（与后端可执行文件同目录）。
COPY --from=backend-build /out/mcp-stdio /usr/local/bin/mcp-stdio
COPY --from=payment-package-smoke /app/plugin-packages/*.yingce-plugin /app/plugin-packages/
# pi 执行进程（上游默认执行体，默认仍是它）：node_modules 与运行文件都在镜像里。
COPY --from=pi-runtime-deps /app/backend/agent-runtime/pi/node_modules /app/backend/agent-runtime/pi/node_modules
COPY backend/agent-runtime/pi/package.json backend/agent-runtime/pi/package-lock.json /app/backend/agent-runtime/pi/
COPY backend/agent-runtime/pi/agent-runtime.mjs /app/backend/agent-runtime/pi/agent-runtime.mjs
# Dramagon runtime（内嵌 Agent 运行时）：只带 Node 执行所需文件，
# 全部依赖是 node: 内置模块，不需要 npm install。
# 两个入口都在：runtime.mjs 是内置执行体（桥优先），runtime-dsh.mjs 是 DSH 执行体
# （adapter 优先）——注册表里登记了第二个 key，镜像里就必须真的有那个入口文件。
# **必须整份非测试文件都在**：runtime.mjs 静态 import bridge-loop/compaction/llm/session，
# 少一个就是「入口文件在、import 即炸」（实测过：镜像里只有 4 个入口文件，Node 起来就报错）。
COPY backend/internal/agent/dramagon/runtime.mjs \
     backend/internal/agent/dramagon/runtime-dsh.mjs \
     backend/internal/agent/dramagon/mcp-server.mjs \
     backend/internal/agent/dramagon/bridge-loop.mjs \
     backend/internal/agent/dramagon/compaction.mjs \
     backend/internal/agent/dramagon/llm.mjs \
     backend/internal/agent/dramagon/session.mjs \
     backend/internal/agent/dramagon/package.json \
     /app/backend/internal/agent/dramagon/
COPY backend/internal/agent/dramagon/adapters/dsh.mjs \
     backend/internal/agent/dramagon/adapters/registry.mjs \
     /app/backend/internal/agent/dramagon/adapters/

# DSH 执行体（CLI 形态）：CLI 本体与影策 profile 都必须**在镜像里**——
# 只把 adapter 放进镜像，运行时探测仍会得到「CLI 未安装」（版本门槛见
# backend/internal/agent/runtime/registry.go 的 MinVersion）。
# ① CLI：从 dsh-install stage 取（那个 stage 里带 arm64 编译原生模块所需的工具链），
#    PATH 上有 `dsh`，后端进程的 PATH 由 runtime_env.go 透传。
# ② profile：影策 profile 落在 $DSH_HOME/profiles/yingce（DSH 按 DSH_HOME 找 profile；
#    DSH_HOME 由部署编排注入，默认 /opt/dsh）。profile 只声明拓扑与 bundle，
#    渠道 ID / origin / SKU 等运行期事实由每次 run 注入。
COPY --from=dsh-install /usr/local/lib/node_modules/@deepseek-ai/dsh /usr/local/lib/node_modules/@deepseek-ai/dsh
# dsh 的可执行入口在 npm 里是**符号链接**（指向包内 lib/bin.js）。COPY 会把符号链接解成普通文件，
# 而那个文件按同目录 import 相对模块 → 找不到（ERR_MODULE_NOT_FOUND: /usr/local/bin/bin-*.js）。
# 所以这里显式重建与 npm 一致的相对符号链接，而不是 COPY 那个链接本身。
RUN ln -sf ../lib/node_modules/@deepseek-ai/dsh/lib/bin.js /usr/local/bin/dsh \
    && mkdir -p /opt/dsh/profiles/yingce
COPY deploy/dsh/profile-yingce/ /opt/dsh/profiles/yingce/
ENV DSH_HOME=/opt/dsh

USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:8080/api/health/ready >/dev/null || exit 1
CMD ["yingce-backend"]
