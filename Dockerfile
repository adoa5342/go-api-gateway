FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY mock-upstream ./mock-upstream
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /gateway ./cmd/gateway && \
    go build -trimpath -ldflags="-s -w" -o /mock ./mock-upstream

FROM alpine:3.23 AS mock
COPY --from=build /mock /usr/local/bin/mock
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/mock"]

FROM alpine:3.23 AS gateway
WORKDIR /app
COPY --from=build /gateway /usr/local/bin/gateway
COPY config.yaml .
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/gateway"]
