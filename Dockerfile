# The gate action's runtime (ADR 0017): priskinator, the pinned ast-grep, and
# git. The image workflow publishes it, and action.yml names it by digest.
#
# Both stages pin their base by digest and nothing is installed with a package
# manager, so a build uses only what this commit names.

# Always the builder's own platform: Go cross-compiles, so building for another
# one needs no emulation.
FROM --platform=$BUILDPLATFORM dhi.io/golang:1.27.5-debian13-dev@sha256:d6297847c2090ed587eb7f43e24042501d2cd30bf2b246bd4be7abec81d1e709 AS build
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY scripts/ast-grep-from-lock.go mise.lock /tmp/
RUN mkdir /out && go run /tmp/ast-grep-from-lock.go /tmp/mise.lock "$TARGETARCH" /out/ast-grep
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 GOARCH="$TARGETARCH" go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/priskinator ./cmd/priskinator

# Docker's hardened git image: git, CA certificates and glibc, which ast-grep
# needs, with no shell or package manager.
FROM dhi.io/git:2.47.3-debian13@sha256:38a20eee7fb144fdeac241bc909eb6333e9152761f7f6a3d96119caa0bcd6de9
COPY --from=build /out/ /usr/local/bin/
# The user that GitHub-hosted runners run as. The job's files belong to it, so any
# other non-root user could not write the job summary or a step output.
USER 1001:1001
ENTRYPOINT ["/usr/local/bin/priskinator"]
