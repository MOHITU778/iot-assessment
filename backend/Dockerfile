# syntax=docker/dockerfile:1
FROM golang:1.24-alpine AS build
WORKDIR /src
# Dependencies first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# distroless/static: no shell or package manager, includes CA certs (for TLS brokers), runs as non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /app/server
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=4s --start-period=20s --retries=3 CMD ["/app/server", "healthcheck"]
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
