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

# GnuPG 1.4, for the signatures of group control messages. Later versions
# cannot check those of de.*, made with a key in the format of PGP 2 and with
# MD5. Alpine has no package of it. The checksum was taken after a check of the
# release signature with the key D8692123C4065DEA5E0F3AB5249B39D24F25E3B6.
FROM --platform=$BUILDPLATFORM docker.io/library/alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS gnupg
RUN apk add --no-cache make zig
WORKDIR /src
RUN wget -q https://gnupg.org/ftp/gcrypt/gnupg/gnupg-1.4.23.tar.bz2 && \
    echo 'c9462f17e651b6507848c08c430c791287cd75491f8b5a8b50c6ed46b12678ba  gnupg-1.4.23.tar.bz2' | sha256sum -c && \
    tar -xjf gnupg-1.4.23.tar.bz2 --strip-components=1
# CVE-2025-68973: this loop counts each byte twice, and can so write behind the
# buffer. 1.4.23 is the last release of 1.4. gonn does not get GnuPG there, as
# it makes the armor itself, but the program reads what strangers send.
RUN loop='for(; n < size \&\& afx->buffer_pos < afx->buffer_len;' && \
    sed -i "s/$loop n++ )/$loop )/" g10/armor.c && \
    grep -A1 "for(; n < size && afx->buffer_pos < afx->buffer_len; )" g10/armor.c | grep -qF 'buf[n++] ='
ARG TARGETARCH
# zig is a C compiler for all architectures with a static musl, so this stage
# needs no emulator either. configure looks for a linker by name, hence LD.
# Only what checks a signature is built: no ciphers, card, agent, key servers,
# or programs to call. -fcommon because the source of 2018 defines variables
# in its headers, which compilers refuse since 2020.
RUN case "$TARGETARCH" in \
        amd64) host=x86_64-linux-musl ;; \
        arm64) host=aarch64-linux-musl ;; \
        *) echo "no GnuPG for the architecture $TARGETARCH" >&2; exit 1 ;; \
    esac && \
    ./configure --quiet --build="$(uname -m)-linux-musl" --host="$host" \
        CC="zig cc -target $host" LD="zig ld.lld" AR="zig ar" RANLIB="zig ranlib" \
        CFLAGS="-O2 -fcommon -fstack-protector-strong" LDFLAGS="-static -s" \
        --disable-dependency-tracking --enable-minimal \
        --enable-rsa --enable-sha256 --enable-sha512 \
        --disable-keyserver-helpers --disable-nls --disable-gnupg-iconv \
        --disable-regex --disable-asm --with-included-zlib \
        --without-readline --without-libcurl && \
    for dir in intl zlib util mpi cipher; do make -s -j4 -C "$dir" || exit 1; done && \
    make -s -j4 -C g10 gpg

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
# A program of its own under the GPL, which wants its text to come along.
COPY --from=gnupg /src/g10/gpg /usr/local/bin/gpg1
COPY --from=gnupg --chown=0:0 /src/COPYING /usr/share/licenses/gnupg/COPYING
ARG VERSION=devel
ARG COMMIT=unknown
LABEL org.opencontainers.image.title="gonn" \
      org.opencontainers.image.source="https://github.com/isotopp/gonn" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT" \
      org.opencontainers.image.licenses="Unlicense AND GPL-3.0-or-later"
# No other GONN_ variable: each beats site.yaml, and `gonn config set` of its
# key would do nothing.
ENV GONN_SITE=/etc/gonn/site
USER 119:119
ENTRYPOINT ["gonn"]
CMD ["serve"]
