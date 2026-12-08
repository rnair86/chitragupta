FROM --platform=$BUILDPLATFORM node:26-bookworm-slim@sha256:c54438ba7af5c051f986abcbd084d07111a0c442343f3c27941806a4dddcb57c AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN npm i -g "$(node -p 'require("./package.json").packageManager')" && pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm@sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34 AS backend
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src/backend
COPY backend/ ./
COPY --from=frontend /src/backend/internal/transport/http/web/dist/ ./internal/transport/http/web/dist/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/chitragupta ./cmd/chitragupta

FROM --platform=$BUILDPLATFORM alpine:3@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc AS assets
ARG TARGETARCH
RUN apk add --no-cache curl tar unzip xz
COPY build/ /src/build/
RUN sh /src/build/fetch.sh typst /out/typst "$TARGETARCH" \
    && sh /src/build/fetch.sh fonts /out/fonts \
    && mkdir /out/data

# UID/GID 65532 is permanent: existing data folders are owned by it.
FROM gcr.io/distroless/static:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=backend /out/chitragupta /usr/local/bin/chitragupta
COPY --from=assets /out/typst/typst /usr/local/bin/typst
COPY --from=assets /out/typst/LICENSE /out/typst/NOTICE /usr/share/chitragupta/licenses/typst/
COPY --from=assets /out/fonts/ /usr/share/chitragupta/fonts/
COPY LICENSE THIRD_PARTY_NOTICES /usr/share/chitragupta/
COPY --from=assets --chown=65532:65532 /out/data /data
USER 65532:65532
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --start-interval=1s \
    CMD ["/usr/local/bin/chitragupta", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/chitragupta"]
