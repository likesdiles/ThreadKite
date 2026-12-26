FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/*.go ./web/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/threadline ./cmd/threadline

FROM scratch
COPY --from=build /out/threadline /threadline
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/threadline","-relay-server","-bind","0.0.0.0","-port","8080"]
