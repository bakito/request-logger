# always build on the native platform and cross compile, so no emulation is needed
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

WORKDIR /build

RUN apk add --no-cache upx

# shared by all target platforms, and only repeated if the dependencies change
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} \
    go build -trimpath \
      -ldflags="-w -s -X github.com/bakito/request-logger/version.Version=${VERSION}" \
      -o request-logger . && \
    upx -q request-logger

# application image

FROM scratch

LABEL maintainer="bakito <github@bakito.ch>"
EXPOSE 8080
USER 1001
ENTRYPOINT ["/go/bin/request-logger"]

COPY --from=builder /build/request-logger /go/bin/request-logger
