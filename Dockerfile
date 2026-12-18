FROM node:22-bookworm-slim AS web-builder
WORKDIR /build/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.25-bookworm AS go-builder
WORKDIR /build
ARG GOPROXY=https://proxy.golang.org,direct
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -tags=nomsgpack -trimpath -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -tags=nomsgpack -trimpath -o /out/worker ./cmd/worker

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata poppler-utils \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --no-create-home --uid 10001 app
WORKDIR /app
COPY --from=go-builder /out/api /out/worker /app/
COPY --from=web-builder /build/web/dist /app/web/dist
ENV TZ=Asia/Shanghai
USER 10001
EXPOSE 8080
CMD ["/app/api"]
