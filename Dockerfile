# © 2026 NetApp Inc., and its contributors

# Release builds pass GO_VERSION from .go.env.
ARG GO_VERSION=1.27.4
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION} AS builder

SHELL ["/bin/bash", "-c"]

ARG INSTALL_DIR=/opt/mcp
ARG BUILD_DIR=/opt/home
ARG VERSION=1.0.0
ARG COMMIT=HEAD
ARG JUST_VERSION=1.42.4
ARG BUILDARCH
ARG TARGETARCH

WORKDIR $BUILD_DIR

RUN mkdir -p $INSTALL_DIR

COPY . .

# Run build checks on the host architecture, then compile for the image platform.
RUN set -euo pipefail; \
  case "$BUILDARCH" in amd64) arch=x86_64 ;; arm64) arch=aarch64 ;; *) exit 1 ;; esac; \
  wget -O - "https://github.com/casey/just/releases/download/${JUST_VERSION}/just-${JUST_VERSION}-${arch}-unknown-linux-musl.tar.gz" \
    | tar -xz -C /usr/local/bin just

RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  BUILD_COMMIT="$COMMIT" just VERSION="$VERSION" GOARCH="$TARGETARCH" build

RUN cp -a $BUILD_DIR/eseries-mcp $INSTALL_DIR/
RUN cp -a $BUILD_DIR/conf $INSTALL_DIR/

FROM gcr.io/distroless/static-debian13:debug

ARG INSTALL_DIR=/opt/mcp

COPY --from=builder $INSTALL_DIR $INSTALL_DIR

WORKDIR $INSTALL_DIR
COPY LICENSE ./LICENSE
COPY third_party/mergo/LICENSE ./licenses/mergo/LICENSE

ENTRYPOINT ["./eseries-mcp"]
CMD ["start"]

