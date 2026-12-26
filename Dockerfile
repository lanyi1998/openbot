FROM node:22-alpine AS web-builder

WORKDIR /src/web
RUN npm install -g pnpm@12.5.1 --no-audit --no-fund
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN --mount=type=cache,target=/pnpm/store \
    pnpm install --frozen-lockfile --store-dir=/pnpm/store
COPY web ./
RUN pnpm build:server

FROM golang:1.26-alpine AS builder

WORKDIR /src
RUN apk add --no-cache build-base

COPY go.mod go.sum ./

# 利用 BuildKit 挂载模块缓存，避免重复下载依赖
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY web ./web
COPY --from=web-builder /src/web/dist ./web/dist

# 加上了 --mount=type=cache，让 GOCACHE 在 CI 每次构建时得以持久化复用。
# 前端 dist 已在前面的 web-builder 阶段通过 pnpm build:server 生成，并通过 go:embed 内嵌进二进制。
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /out/webserver cmd/web/main.go

FROM alpine:latest

RUN apk add --no-cache ca-certificates tzdata docker-cli docker-cli-buildx

WORKDIR /app

COPY --from=builder /out/webserver /app/webserver

# Keep the runtime's build inputs in the control image for host-side builds.
COPY Dockerfile.bot go.mod go.sum /app/bot-build/
COPY cmd/bot-runtime /app/bot-build/cmd/bot-runtime
COPY internal/skills /app/bot-build/internal/skills
COPY internal/workspace /app/bot-build/internal/workspace
COPY internal/localfiles /app/bot-build/internal/localfiles
COPY internal/mcpclient /app/bot-build/internal/mcpclient

RUN mkdir -p /app/data/ /app/logs/ /app/configs/ /app/skills/shared/

ENV GIN_MODE=release \
    APP_ENV=prod

EXPOSE 8080

ENTRYPOINT ["/app/webserver"]
