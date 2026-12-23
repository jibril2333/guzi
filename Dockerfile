# Multi-stage build producing a small static-binary image.
#
# modernc.org/sqlite is a pure-Go SQLite driver, so CGO_ENABLED=0 gives a fully
# static binary. The web SPA is compiled in via //go:embed (webfs.go), so there
# is nothing else to copy at runtime.

# --- build ---
FROM golang:1.26-alpine AS build
WORKDIR /src
# Module download is a separate layer so it stays cached until go.mod/go.sum
# change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The commit being built. /api/health reports it, and the deploy workflow waits
# until the NAS answers with this value.
ARG GIT_SHA=dev
ENV CGO_ENABLED=0
RUN go build -trimpath \
      -ldflags="-s -w -X main.version=${GIT_SHA}" \
      -o /out/guzi ./cmd/guzi

# --- runtime ---
FROM alpine:3.23
# ca-certificates: every source is read over TLS. tzdata: announcement dates
# are in JST.
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/guzi /usr/local/bin/guzi
ENV GUZI_ADDR=0.0.0.0:3020 \
    GUZI_DATA=/data \
    TZ=Asia/Tokyo
# Mount point for the database and images. World-writable so the container also
# starts under an arbitrary --user without a mount.
RUN mkdir -p /data && chmod 1777 /data
# The card on a Homepage dashboard. The address of the site is not known here;
# homepage.href belongs to the container. Raise v when the icon changes:
# browsers keep the picture of an address for a week.
LABEL homepage.group="本地服务" \
      homepage.name="谷子" \
      homepage.icon="https://cdn.jsdelivr.net/gh/jibril2333/guzi@main/web/icon.svg?v=2"
EXPOSE 3020
ENTRYPOINT ["guzi"]
