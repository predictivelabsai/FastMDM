# Web (templ) image for FastMDM. Build from the repo root:
#   docker build -f deploy/web.Dockerfile -t fastmdm .
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY core ./core
COPY web ./web
RUN go work init ./core ./web
WORKDIR /src/web
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1100 && templ generate
RUN CGO_ENABLED=0 go build -tags timetzdata -ldflags "-s -w" -o /out/fastmdm .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
  && adduser -D -H -u 65532 -s /sbin/nologin app
COPY --from=build /out/fastmdm /fastmdm
ENV ADDR=:8080
EXPOSE 8080
USER 65532:65532
WORKDIR /tmp
ENTRYPOINT ["/fastmdm"]
