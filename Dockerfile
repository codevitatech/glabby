ARG DOCKER_PROXY=docker.io

# Pinned by tag and digest: the official golang images set GOTOOLCHAIN=local,
# so go.mod's toolchain line does not apply here; a floating 1.27-alpine could
# build with an older Go (#272). Bump with go.mod's toolchain.
FROM ${DOCKER_PROXY}/library/golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG VERSION=dev
# CI passes GODEBUG=tlsmlkem=0: its network drops the post-quantum TLS
# handshake, so go mod download would time out. Empty elsewhere.
ARG GODEBUG
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X gitlab.com/codevita-solutions/glabby/internal/app.Version=${VERSION}" \
    -o /out/glabby ./cmd/glabby

FROM ${DOCKER_PROXY}/library/alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
RUN apk add --no-cache ca-certificates git \
    && adduser -D -h /home/app app
COPY --from=build /out/glabby /usr/local/bin/glabby
USER app
ENV HOME=/home/app
WORKDIR /home/app
ENTRYPOINT ["/usr/local/bin/glabby"]
