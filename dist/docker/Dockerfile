ARG BASE_IMAGE=debian:bookworm-slim
ARG GOLANG_VERSION="pass-in-as-build-arg"
ARG GOLANG_IMAGE=golang:${GOLANG_VERSION}-bookworm

FROM --platform=${TARGETPLATFORM} ${BASE_IMAGE} AS debian-target
FROM --platform=${BUILDPLATFORM} ${GOLANG_IMAGE} AS build

ARG SYSROOT_BUILD=/sysroot-build
ARG TARGETPLATFORM
ARG VERSION=dev

COPY dist/docker/buildenv.sh /buildenv.sh

RUN . /buildenv.sh && \
    dpkg --add-architecture ${TARGETARCH} && \
    apt-get -y update && \
    apt-get install -y crossbuild-essential-${TARGETARCH} findutils make \
    pkg-config libseccomp2:${TARGETARCH} libseccomp-dev:${TARGETARCH} libc6-dev:${TARGETARCH}

COPY --from=debian-target / ${SYSROOT_BUILD}

RUN . /buildenv.sh && \
    mkdir /download && cd /download && chown _apt:root /download && \
    apt-get -y -o Dir=${SYSROOT_BUILD} update && apt-get download -y \
    $(apt-cache depends --recurse --no-recommends --no-suggests \
    --no-conflicts --no-breaks --no-replaces --no-enhances --no-pre-depends \
    libc6-dev:${TARGETARCH} linux-libc-dev:${TARGETARCH} pkg-config:${TARGETARCH} \
    libseccomp2:${TARGETARCH} libseccomp-dev:${TARGETARCH} | \
    grep "^\w" | sort | uniq | grep "${GREP_TARGETARCH}") \
    libtirpc-common && \
    dpkg --force-architecture --root ${SYSROOT_BUILD} -i *.deb && cd / && rm -rf /download

WORKDIR /build
COPY . /build

RUN . /buildenv.sh && \
    echo ${VERSION} > VERSION && \
    export PKG_CONFIG_PATH= \
    export PKG_CONFIG_SYSROOT_DIR=${SYSROOT_BUILD} \
    export PKG_CONFIG_LIBDIR=${SYSROOT_BUILD}/usr/lib/${DEBIANARCH}-linux-gnu/pkgconfig \
    export CC=${DEBIANARCH}-linux-gnu-gcc && \
    export CFLAGS="--sysroot=${SYSROOT_BUILD}" && \
    export CGO_CFLAGS="$(go env CGO_CFLAGS) --sysroot=${SYSROOT_BUILD}" && \
    export CGO_LDFLAGS="$(go env CGO_CFLAGS) --sysroot=${SYSROOT_BUILD}" && \
    export CGO_ENABLED=1 && \
    export GOCACHE=/go-cache && \
    export GOMODCACHE=/gomod-cache && \
    ./mconfig -c ${DEBIANARCH}-linux-gnu-gcc --with-suid --prefix=/opt/apptainer && \
    make -C builddir && make -C builddir install

FROM debian-target AS rootfs

RUN apt-get -y update && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    libseccomp2 squashfs-tools cryptsetup libfuse3-3 squashfuse fuse2fs \
    fuse-overlayfs fakeroot openssl readline-common ca-certificates && \
    rm -rf /var/lib/apt/lists/* && \
    ln -s /opt/apptainer/bin/apptainer /usr/bin/apptainer

FROM scratch

COPY --from=rootfs / /
COPY --from=build /opt/apptainer /opt/apptainer

CMD ["/usr/bin/apptainer"]
