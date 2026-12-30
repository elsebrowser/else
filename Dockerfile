ARG GO_VERSION=1
FROM golang:${GO_VERSION}-bookworm AS go

FROM ubuntu:26.04 AS linux
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git make \
    && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
WORKDIR /src
COPY . .

FROM linux AS build
RUN --mount=type=cache,target=/root/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    make build

FROM scratch AS cli
COPY --from=build /src/bin/ /

FROM linux AS ci
# Rerun the tests without clearing the Go cache mounts.
ARG CI_RUN
RUN --mount=type=cache,target=/root/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOFLAGS=-count=1 make ci
