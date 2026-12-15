# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS payment-package-build

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY

RUN apk add --no-cache nodejs unzip zip

WORKDIR /src
# 鎻掍欢鍙笅杞藉疄闄呬緷璧栵紝涓嶄负鍥涗釜灏忕▼搴忛鍙栨暣涓笟鍔″悗绔殑妯″潡鍥俱€?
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

FROM golang:1.26-alpine AS backend-build

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=$GOPROXY

RUN apk add --no-cache build-base

WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
# go.mod 鍚湰鍦?replace锛坓ithub.com/casdoor/go-sms-sender => ./third_party/go-sms-sender锛夈€?
# go mod download 瑙ｆ瀽渚濊禆鏃跺氨闇€瑕佽鍒拌鐩綍鐨?go.mod锛岃€岃繖琛屾墽琛屾椂瀹屾暣婧愮爜灏氭湭澶嶅埗锛?
# 缂轰簡瀹冧細鎶?"reading third_party/go-sms-sender/go.mod: no such file or directory"銆?
# 鍚庨潰 COPY backend ./ 浼氳鐩栦负瀹屾暣婧愮爜锛岃繖閲屽彧涓鸿渚濊禆瑙ｆ瀽閫氳繃銆?
COPY backend/third_party ./third_party
# 妯″潡淇濈暀鍦ㄦ櫘閫氶暅鍍忓眰涓紝渚涘悗缁紪璇戝強璺?Runner 鐨?GHA 灞傜紦瀛樺鐢ㄣ€?
RUN go mod download
COPY backend ./
COPY VERSION /src/VERSION
ARG BUILD_VERSION
ARG BUILD_COMMIT=unknown
ARG BUILD_TIME=unknown
RUN --mount=type=cache,target=/root/.cache/go-build set -eu; \
    version="${BUILD_VERSION:-$(tr -d '\r\n' </src/VERSION)}"; \
    ldflags="-s -w -X yingce/backend/internal/buildinfo.Version=${version} -X yingce/backend/internal/buildinfo.Commit=${BUILD_COMMIT} -X yingce/backend/internal/buildinfo.BuildTime=${BUILD_TIME}"; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/yingce-backend ./cmd/server; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/migrate-schema ./cmd/migrate-schema; \
    CGO_ENABLED=1 GOOS=linux go build -trimpath -ldflags="$ldflags" -o /out/migrate-sqlite-postgres ./cmd/migrate-sqlite-postgres

FROM node:22.19-alpine AS pi-runtime-deps

WORKDIR /app/backend/agent-runtime/pi
COPY backend/agent-runtime/pi/package.json backend/agent-runtime/pi/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts

FROM node:22.19-alpine

ARG BUILD_VERSION
ARG BUILD_COMMIT=unknown
ARG BUILD_TIME=unknown
LABEL org.opencontainers.image.version="${BUILD_VERSION}" \
      org.opencontainers.image.revision="${BUILD_COMMIT}" \
      org.opencontainers.image.created="${BUILD_TIME}"

# ffmpeg/ffprobe：短剧抽取剧情段视频最后一帧、时间线合成成片与视频播放转码。
RUN apk add --no-cache ca-certificates tzdata wget ffmpeg postgresql17-client yt-dlp chromium \
        fontconfig font-noto-cjk font-noto-cjk-extra tesseract-ocr tesseract-ocr-data-chi_sim tesseract-ocr-data-eng \
    && find /usr/share/fonts/noto -name 'Noto*CJK-*.ttc' ! -name '*-Regular.ttc' ! -name '*-Bold.ttc' ! -name '*-Black.ttc' ! -name '*-Light.ttc' -delete \
    && for family in Sans Serif; do \
         for weight in Regular Bold Black Light; do \
           test -s "/usr/share/fonts/noto/Noto${family}CJK-${weight}.ttc" || exit 1; \
         done; \
       done \
    && fc-cache -f /usr/share/fonts/noto \
    && fc-list :lang=zh family | grep -q 'Noto Sans CJK SC' \
    && fc-list :lang=zh family | grep -q 'Noto Serif CJK SC' \
    && tesseract --list-langs | grep -qx chi_sim \
    && tesseract --list-langs | grep -qx eng \
    && addgroup -S app \
    && adduser -S app -G app

WORKDIR /app
ENV GIN_MODE=release
ENV CANVAS_BACKEND_ADDR=:8080
ENV CANVAS_BACKEND_DATA_DIR=/data

RUN mkdir -p /data && chown -R app:app /data
COPY backend/clip-worker/ /app/clip-worker/
COPY --from=backend-build /out/yingce-backend /usr/local/bin/yingce-backend
COPY --from=backend-build /out/migrate-schema /usr/local/bin/migrate-schema
COPY --from=backend-build /out/migrate-sqlite-postgres /usr/local/bin/migrate-sqlite-postgres
COPY --from=payment-package-smoke /app/plugin-packages/*.yingce-plugin /app/plugin-packages/
COPY --from=pi-runtime-deps /app/backend/agent-runtime/pi/node_modules /app/backend/agent-runtime/pi/node_modules
COPY backend/agent-runtime/pi/package.json backend/agent-runtime/pi/package-lock.json /app/backend/agent-runtime/pi/
COPY backend/agent-runtime/pi/agent-runtime.mjs /app/backend/agent-runtime/pi/agent-runtime.mjs

USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:8080/api/health/ready >/dev/null || exit 1
CMD ["yingce-backend"]

