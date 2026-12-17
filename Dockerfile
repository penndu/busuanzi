ARG GO_IMAGE=golang:1.26.12-alpine
ARG NODE_IMAGE=node:24-alpine
ARG RUNTIME_IMAGE=alpine:3.23

FROM ${GO_IMAGE} AS builder
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app/busuanzi .

FROM ${NODE_IMAGE} AS ts-builder
WORKDIR /app
COPY dist/package.json dist/pnpm-lock.yaml ./
RUN npm install -g pnpm@10 && pnpm install --frozen-lockfile
COPY dist/ ./
RUN pnpm run build && rm -rf node_modules

FROM ${RUNTIME_IMAGE}
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 busuanzi \
    && adduser -S -D -H -u 10001 -G busuanzi busuanzi
WORKDIR /app

COPY --from=builder /app/busuanzi /app/busuanzi
COPY --from=ts-builder /app /app/dist-template
COPY config.yaml entrypoint.sh /app/
RUN chmod 0555 /app/busuanzi /app/entrypoint.sh \
    && mkdir -p /app/dist \
    && chown -R busuanzi:busuanzi /app/dist

USER 10001:10001
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=4s --start-period=10s --retries=3 \
    CMD wget -q -T 3 -O /dev/null http://127.0.0.1:8080/readyz || exit 1
ENTRYPOINT ["/app/entrypoint.sh"]
