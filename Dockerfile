# syntax=docker/dockerfile:1

# 1. The UI into web/dist (the UI kit comes from the aemarket submodule).
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2. The static Go binary with web/dist embedded, cross-compiled.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG VERSION=docker
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" -o /aefin ./cmd/aefin
RUN mkdir -p /data && chown 65532:65532 /data

# 3. Runtime: distroless static, nonroot.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /aefin /aefin
COPY --from=build --chown=65532:65532 /data /data
USER 65532:65532
ENV AEFIN_LISTEN=0.0.0.0:8080 AEFIN_DATA_DIR=/data
EXPOSE 8080
ENTRYPOINT ["/aefin"]
CMD ["serve"]
