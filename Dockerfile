FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG SERVICE
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/vyshbuild ./cmd/${SERVICE}

FROM alpine:3.24
RUN mkdir -p /data && chown 65532:65532 /data
COPY --from=build /out/vyshbuild /usr/local/bin/vyshbuild
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/vyshbuild"]
