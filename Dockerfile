# The gate action's runtime (ADR 0017): priskinator, the pinned ast-grep, and
# git. The image workflow publishes it, and action.yml names it by digest.
#
# Both stages pin their base by digest and nothing is installed with a package
# manager, so a build uses only what this commit names.

# Always the builder's own platform: Go cross-compiles, so building for another
# one needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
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

# Debian with git and CA certificates. ast-grep needs glibc, so not Alpine.
FROM buildpack-deps:trixie-scm@sha256:89616a31658cb4824ce7265ae639c9240d91662ac28a88538e644b5ae277e02f
COPY --from=build /out/ /usr/local/bin/
# The user that GitHub-hosted runners run as. The job's files belong to it, so any
# other non-root user could not write the job summary or a step output.
USER 1001:1001
ENTRYPOINT ["/usr/local/bin/priskinator"]
