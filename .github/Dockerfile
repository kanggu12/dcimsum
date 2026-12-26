# The release image, built by goreleaser (.github/goreleaser.yaml) from the binaries it built:
# its build context holds linux/amd64/dcimsum and linux/arm64/dcimsum and the licenses, and nothing else.
#
#   docker run -d --name dcimsum -p 8740:8740 -v dcimsum-data:/data ghcr.io/kanggu12/dcimsum
#   docker logs dcimsum        the link that sets it up
#
# The Dockerfile at the top of the repository makes the same image from the source, pages and all,
# and is the one for `docker build .`. This one compiles nothing: the image of a release has the
# very binaries of its archives in it. Their last stages are the same and are kept so.
#
# The bases are pinned by digest, as the actions in the workflows are by commit: a release is
# built from what was looked at.

# The data folder, made on the machine that builds: the image below has no shell to make it.
FROM --platform=$BUILDPLATFORM gcr.io/distroless/static-debian13:debug@sha256:a97e59debfbb00f104068c1de7d9c6d4163abc117d437d97797ba31b14e9ce9f AS data
RUN ["/busybox/mkdir", "-p", "-m", "0700", "/out/data"]

# No shell and no package manager, only CA certificates, time zones and a user without rights
# (nonroot, 65532): the server is the one program in it.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG TARGETPLATFORM
# Owned by the user the server runs as and closed to others, so that a new volume mounted here
# is too: Docker fills a new named volume from the folder it is mounted over, owner and mode
# included. The folder is copied as an entry of /out: COPY of the folder itself would copy only
# what is in it, into a new folder with mode 0755.
COPY --from=data --chown=65532:65532 /out/ /
COPY $TARGETPLATFORM/dcimsum /usr/local/bin/dcimsum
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
