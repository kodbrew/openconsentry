# syntax=docker/dockerfile:1

# Panel (React) build.
FROM --platform=$BUILDPLATFORM node:24.12.0-alpine AS web
WORKDIR /src
COPY package.json package-lock.json ./
COPY web/package.json web/
COPY sdk/js/node/package.json sdk/js/node/
COPY sdk/js/react/package.json sdk/js/react/
COPY sdk/js/react-native/package.json sdk/js/react-native/
COPY examples/signup/package.json examples/signup/
COPY docs/package.json docs/
RUN npm ci --workspace web --include-workspace-root=false --no-audit --no-fund
COPY web/ web/
# The panel's theme tests read the shared contrast vectors; tsc -b type-checks them.
COPY sdk/theme-vectors.json sdk/
RUN mkdir -p internal/panel/ui && npm run build --workspace web

# Server build with the panel embedded.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY sdk/go/go.mod sdk/go/
RUN go mod download
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/internal/panel/ui/dist internal/panel/ui/dist
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -tags ui -ldflags "-s -w -X main.version=${VERSION}" -o /out/openconsentry ./cmd/openconsentry

# Runtime: static binary, no shell, non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/openconsentry /openconsentry
USER nonroot:nonroot
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=4s --start-period=10s --retries=3 CMD ["/openconsentry", "healthcheck"]
ENTRYPOINT ["/openconsentry"]
CMD ["serve"]
