# The image of gonn: `make image` builds it, `make image-test` tries it.
#
# The base images are named by version, and by the digest of the index for all
# architectures. To change one, take the digest from the registry:
#   skopeo inspect --format '{{.Digest}}' docker://docker.io/library/alpine:3.25.1

# The compiler runs on the building machine's own architecture, also when the
# image is for another one.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-alpine3.25@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 119 gonn && \
    adduser -S -D -H -h /etc/gonn -u 119 -G gonn gonn && \
    mkdir /empty
WORKDIR /src
COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=devel
ARG COMMIT=unknown
# As `make build`. The quotes are for a commit with the mark "(modified)".
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -mod=vendor \
    -ldflags "-X 'main.version=$VERSION' -X 'main.commit=$COMMIT'" \
    -o /usr/local/bin/gonn ./cmd/gonn

# Nothing runs in this stage, files are only copied: a RUN would need an
# emulator when the image is for another architecture.
FROM docker.io/library/alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
COPY --from=build /etc/passwd /etc/group /etc/
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
# The mount points belong to gonn, so that an empty named volume does too.
COPY --from=build --chown=119:119 /empty /etc/gonn
COPY --from=build --chown=119:119 /empty /var/spool/news
COPY --from=build /usr/local/bin/gonn /usr/local/bin/gonn
ARG VERSION=devel
ARG COMMIT=unknown
LABEL org.opencontainers.image.title="gonn" \
      org.opencontainers.image.source="https://github.com/isotopp/gonn" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT" \
      org.opencontainers.image.licenses="Unlicense"
# No other GONN_ variable: each beats site.yaml, and `gonn config set` of its
# key would do nothing.
ENV GONN_SITE=/etc/gonn/site
USER 119:119
ENTRYPOINT ["gonn"]
CMD ["serve"]
