FROM golang:1.26.4 AS build
WORKDIR /src/gateway
COPY shared/go.mod shared/go.sum /src/shared/
COPY gateway/go.mod gateway/go.sum ./
ARG GOPROXY=https://goproxy.cn|https://proxy.golang.org
RUN go mod download
COPY shared /src/shared
COPY gateway /src/gateway
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/space-gateway .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates curl jq
COPY --from=build /out/space-gateway /usr/local/bin/space-gateway
COPY gateway/deploy/entrypoint.sh /usr/local/bin/gateway-entrypoint
ENTRYPOINT ["gateway-entrypoint"]
