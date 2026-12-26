# The gate action's runtime (ADR 0017): priskinator, the pinned ast-grep and
# gitleaks, and git. The image workflow publishes it, and action.yml names it by
# digest.
#
# Every stage pins its base by digest, and mise checks what it installs against
# mise.lock, so a build uses only what this commit names.

# The scanners, at the versions and checksums mise.toml and mise.lock pin. mise
# can fetch another platform's binaries, so this needs no emulation.
FROM --platform=$BUILDPLATFORM jdxcode/mise:2026.12.18-debian@sha256:be3c27c4f603c8bba9a4ab09ab9d6d1ed98ec06133f20c53ced9de7d54ffca30 AS tools
ARG TARGETARCH
ENV MISE_ARCH=$TARGETARCH MISE_TRUSTED_CONFIG_PATHS=/tools
WORKDIR /tools
COPY mise.toml mise.lock ./
RUN mise install aqua:ast-grep/ast-grep aqua:gitleaks/gitleaks \
    && mkdir /out \
    && cp "$(mise where aqua:ast-grep/ast-grep)/ast-grep" "$(mise where aqua:gitleaks/gitleaks)/gitleaks" /out/

# Always the builder's own platform: Go cross-compiles, so building for another
# one needs no emulation.
FROM --platform=$BUILDPLATFORM dhi.io/golang:1.27.5-debian13-dev@sha256:d6297847c2090ed587eb7f43e24042501d2cd30bf2b246bd4be7abec81d1e709 AS build
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 GOARCH="$TARGETARCH" go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/priskinator ./cmd/priskinator

# Docker's hardened git image: git, CA certificates and glibc, which ast-grep
# needs, with no shell or package manager.
FROM dhi.io/git:2.47.3-debian13@sha256:38a20eee7fb144fdeac241bc909eb6333e9152761f7f6a3d96119caa0bcd6de9
COPY --from=tools /out/ /usr/local/bin/
COPY --from=build /out/ /usr/local/bin/
# The user that GitHub-hosted runners run as. The job's files belong to it, so any
# other non-root user could not write the job summary or a step output.
USER 1001:1001
ENTRYPOINT ["/usr/local/bin/priskinator"]
