# Build the web interface, then the program with the interface embedded, then a small image that runs as a normal user.
# The web interface and the program are built on the machine that runs the build (no emulation) and the program
# is cross-compiled for the target platform, so the arm64 image builds as fast as the amd64 one.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH}
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/spng ./cmd/spng
# The file right to open raw ICMP sockets, which the path trace (traceroute) needs. It takes effect when the container
# also gets the capability NET_RAW (cap_add in Compose, --cap-add with docker run). Without it the pings keep working.
# The right is only "permitted": the program switches it on itself, so the image also starts with --cap-drop ALL.
RUN apk add --no-cache libcap && setcap cap_net_raw+p /out/spng
# The data folder belongs to the unprivileged user of the image, so a fresh volume is writable.
RUN mkdir -p /out/data && chown 65532:65532 /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/spng /usr/local/bin/spng
COPY --from=build --chown=65532:65532 /out/data /data
ENV SPNG_DATA_DIR=/data SPNG_SERVER_LISTEN=:8080
# Read by the satellite only: rounds that wait for the server survive a restart of the container.
ENV SPNG_SATELLITE_BUFFER=/data/satellite-buffer.jsonl
VOLUME /data
EXPOSE 8080
USER 65532:65532
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/usr/local/bin/spng", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/spng"]
CMD ["serve"]
