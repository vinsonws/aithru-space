FROM golang:1.26.4 AS build
WORKDIR /src/cloud
COPY shared/go.mod shared/go.sum /src/shared/
COPY cloud/go.mod cloud/go.sum ./
ARG GOPROXY=https://goproxy.cn|https://proxy.golang.org
RUN go mod download
COPY shared /src/shared
COPY cloud/backend ./backend
COPY cloud/web ./web
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/space-cloud ./backend

FROM alpine:3.23
RUN apk add --no-cache ca-certificates curl
COPY --from=build /out/space-cloud /usr/local/bin/space-cloud
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/space-cloud"]
CMD ["-quic", ":8443", "-tcp", ":8443", "-wss", ":8443", "-cert", "/tls/fullchain.pem", "-key", "/tls/privkey.pem"]
