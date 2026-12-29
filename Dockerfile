# The container image from the source in this folder: the pages, the binary with them in it, and
# the image around it, each made in a stage of its own. Docker is all it needs.
#
#   docker build -t dcimsum .
#   docker build -t dcimsum --build-arg VERSION=v0.1.0 .
#   docker buildx build --platform linux/amd64,linux/arm64 -t registry.example.com/dcimsum --push .
#
# The release image is made by .github/Dockerfile instead, from the binaries that the release's
# archives hold, so that the image and the archives of a release have the same program in them.
# That file builds nothing itself and cannot be used without goreleaser; this one starts from the
# source. Their last stages are the same and are kept so.
#
# The bases are pinned by digest, as the actions in the workflows are by commit. Dependabot moves
# the tag and the digest together.

# The pages. They are the same for every platform, so they are built once, on the platform of the
# machine that builds.
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS web
WORKDIR /src/web
# Only what names the packages first: a change of the pages then installs nothing again.
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY web/ ./
# The types of the API are only for the type check, which CI runs: the build does without them.
RUN npm run build

# The binary, with the Go of go.mod's toolchain line. Go makes the program of another processor
# as well as its own, so this stage too runs on the platform of the machine that builds, and an
# arm64 image made on x64 needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS build
WORKDIR /src
COPY go.mod go.sum ./
# The modules and what was compiled stay in the builder's cache, not in a layer.
RUN --mount=type=cache,target=/go/pkg/mod go mod download
# The licenses, which the program prints.
COPY licenses.go LICENSE ./
COPY docs/THIRD_PARTY_NOTICES.md docs/
COPY cmd/ cmd/
COPY internal/ internal/
COPY examples/ examples/
COPY --from=web /src/web/dist/ internal/webui/dist/
# What `dcimsum version` and the pages say. Left out it is "dev": the repository's history is not
# in the build context, so Go cannot name the commit.
ARG VERSION=
ARG TARGETOS TARGETARCH
# Pure Go, SQLite included, with the flags of the release build (.github/goreleaser.yaml).
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X github.com/kanggu12/dcimsum/internal/version.Version=$VERSION" \
    -o /out/dcimsum ./cmd/dcimsum

# The data folder, made on the machine that builds: the image below has no shell to make it.
FROM --platform=$BUILDPLATFORM gcr.io/distroless/static-debian13:debug@sha256:a97e59debfbb00f104068c1de7d9c6d4163abc117d437d97797ba31b14e9ce9f AS data
RUN ["/busybox/mkdir", "-p", "-m", "0700", "/out/data"]

# No shell and no package manager, only CA certificates, time zones and a user without rights
# (nonroot, 65532): the server is the one program in it.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=
LABEL org.opencontainers.image.title="dcimsum" \
      org.opencontainers.image.description="A console for server rooms, with the floor plan, the racks and what every device in them is and does" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.source="https://github.com/kanggu12/dcimsum" \
      org.opencontainers.image.licenses="MIT"
# Owned by the user the server runs as and closed to others, so that a new volume mounted here
# is too: Docker fills a new named volume from the folder it is mounted over, owner and mode
# included. The folder is copied as an entry of /out: COPY of the folder itself would copy only
# what is in it, into a new folder with mode 0755.
COPY --from=data --chown=65532:65532 /out/ /
COPY --from=build /out/dcimsum /usr/local/bin/dcimsum
# Where those of the packages of the image below are, for who looks through its files.
COPY LICENSE docs/THIRD_PARTY_NOTICES.md /usr/share/doc/dcimsum/
ENV DCIMSUM_DATA=/data
USER 65532:65532
EXPOSE 8740
VOLUME ["/data"]
# Whether the server answers, or a gateway is connected, for `docker ps`, `docker compose up --wait` and
# what waits for this container. The first start of a new release brings the database up to date before
# it answers, which takes a while on a large one.
HEALTHCHECK --interval=30s --timeout=10s --retries=3 --start-period=10m --start-interval=2s \
  CMD ["/usr/local/bin/dcimsum", "status"]
ENTRYPOINT ["/usr/local/bin/dcimsum"]
CMD ["serve"]
