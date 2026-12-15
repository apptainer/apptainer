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
    apt-get -y -o Dir=${SYSROOT_BUILD} -o APT::Architecture=${TARGETARCH} -o APT::Architectures=${TARGETARCH} update && \
    apt-get -y -o Dir=${SYSROOT_BUILD} -o APT::Architecture=${TARGETARCH} -o APT::Architectures=${TARGETARCH} -o Dir::Cache::archives=/download --download-only install \
    libc6-dev:${TARGETARCH} linux-libc-dev:${TARGETARCH} pkg-config:${TARGETARCH} \
    libseccomp2:${TARGETARCH} libseccomp-dev:${TARGETARCH} libtirpc-common && \
    if [ "${TARGETARCH}" = "$(dpkg --print-architecture)" ]; then \
        dpkg --force-architecture --root ${SYSROOT_BUILD} -i *.deb; \
    else \
        for deb in *.deb; do dpkg-deb -x "$deb" ${SYSROOT_BUILD}; done; \
        apt-get -y -o Dir=${SYSROOT_BUILD} -o APT::Architecture=${TARGETARCH} -o APT::Architectures=${TARGETARCH} download libc6:${TARGETARCH} && \
        dpkg-deb -x libc6_*_${TARGETARCH}.deb ${SYSROOT_BUILD}; \
    fi && \
    cd / && rm -rf /download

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

FROM --platform=${BUILDPLATFORM} ${BASE_IMAGE} AS rootfs

ARG SYSROOT=/sysroot
ARG TARGETPLATFORM

COPY --from=debian-target / ${SYSROOT}
COPY dist/docker/buildenv.sh /buildenv.sh

RUN . /buildenv.sh && \
    dpkg --add-architecture ${TARGETARCH} && apt-get -y update && \
    mkdir /download && cd download && chown _apt:root /download && \
    apt-get -y -o Dir=${SYSROOT} -o APT::Architecture=${TARGETARCH} -o APT::Architectures=${TARGETARCH} update && \
    apt-get -y -o Dir=${SYSROOT} -o APT::Architecture=${TARGETARCH} -o APT::Architectures=${TARGETARCH} -o Dir::Cache::archives=/download --download-only install \
    libseccomp2:${TARGETARCH} squashfs-tools:${TARGETARCH} cryptsetup:${TARGETARCH} \
    libfuse3-3:${TARGETARCH} squashfuse:${TARGETARCH} fuse2fs:${TARGETARCH} \
    fuse-overlayfs:${TARGETARCH} fakeroot:${TARGETARCH} openssl:${TARGETARCH} \
    readline-common ca-certificates && \
    if [ "${TARGETARCH}" = "$(dpkg --print-architecture)" ]; then \
        dpkg --force-architecture --root ${SYSROOT} -i *.deb; \
    else \
        for deb in *.deb; do dpkg-deb -x "$deb" ${SYSROOT}; done; \
        apt-get -y -o Dir=${SYSROOT} -o APT::Architecture=${TARGETARCH} -o APT::Architectures=${TARGETARCH} download libc6:${TARGETARCH} && \
        dpkg-deb -x libc6_*_${TARGETARCH}.deb ${SYSROOT}; \
    fi && cd / && rm -rf /download && \
    ln -s /opt/apptainer/bin/apptainer ${SYSROOT}/usr/bin/apptainer

COPY --from=build /etc/ssl/certs/ca-certificates.crt ${SYSROOT}/etc/ssl/certs/ca-certificates.crt

FROM scratch

COPY --from=rootfs /sysroot /
COPY --from=build /opt/apptainer /opt/apptainer

CMD ["/usr/bin/apptainer"]
