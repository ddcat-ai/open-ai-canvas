# syntax=docker/dockerfile:1.7

FROM node:22.19-alpine

# 本镜像不装配部署档位（档位只影响前端产物与后端常量表），声明它只为让
# CI 的共享 build-args 块不触发「未声明 build-arg」告警。
ARG CANVAS_DEPLOY_PROFILE=full

RUN apk add --no-cache ca-certificates wget \
    && addgroup -S app \
    && adduser -S app -G app

WORKDIR /app
# Agent 运行时（两个执行体都在镜像里）：
#   · pi（上游默认执行体，默认仍是它）：node_modules 装在 /app/agent-runtime，运行文件同名；
#   · Dramagon（内嵌执行体 / DSH 执行体）：全部依赖是 node: 内置模块，不需要 npm install。
#     整份非测试文件都要在——runtime.mjs 静态 import bridge-loop/compaction/llm/session，缺一个就起不来。
COPY backend/agent-runtime/pi/package.json backend/agent-runtime/pi/package-lock.json /app/agent-runtime/
RUN npm ci --omit=dev --ignore-scripts --prefix /app/agent-runtime
COPY backend/agent-runtime/pi/agent-runtime.mjs /app/agent-runtime/agent-runtime.mjs
COPY backend/internal/agent/dramagon/runtime.mjs \
     backend/internal/agent/dramagon/runtime-dsh.mjs \
     backend/internal/agent/dramagon/mcp-server.mjs \
     backend/internal/agent/dramagon/bridge-loop.mjs \
     backend/internal/agent/dramagon/compaction.mjs \
     backend/internal/agent/dramagon/llm.mjs \
     backend/internal/agent/dramagon/session.mjs \
     backend/internal/agent/dramagon/package.json \
     /app/agent-runtime/
COPY backend/internal/agent/dramagon/adapters/dsh.mjs \
     backend/internal/agent/dramagon/adapters/registry.mjs \
     /app/agent-runtime/adapters/
COPY yingce-agent/server.mjs yingce-agent/run-directories.mjs yingce-agent/session-admission.mjs /app/

ENV NODE_ENV=production
USER app
EXPOSE 8081
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:8081/healthz >/dev/null || exit 1
CMD ["node", "server.mjs"]
