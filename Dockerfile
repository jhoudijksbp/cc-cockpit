# syntax=docker/dockerfile:1
# Builds cc-cockpit with Docker only, so the Mac needs no Go (design D7).
#   docker build --target bin --output type=local,dest=bin .   -> bin/cockpit-darwin-{arm64,amd64}
#   docker build --target feed -t cc-cockpit-feed:local .      -> the feed image
ARG GO_IMAGE=golang:1.26-alpine

FROM ${GO_IMAGE} AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY examples ./examples
ARG VERSION=dev
RUN go test ./... \
 && go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/cockpit-linux ./cmd/cockpit \
 && for arch in arm64 amd64; do \
      GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
        -o /out/cockpit-darwin-$arch ./cmd/cockpit; \
    done

# The feed: one static binary, nothing else. install.sh runs it read-only,
# without capabilities, as the owner of the sessions directory.
FROM scratch AS feed
COPY --from=build /out/cockpit-linux /cockpit
EXPOSE 8080
ENTRYPOINT ["/cockpit", "feed"]

FROM scratch AS bin
COPY --from=build /out/cockpit-darwin-arm64 /out/cockpit-darwin-amd64 /
