# syntax=docker/dockerfile:1
FROM golang:1.24-alpine AS build
WORKDIR /src
# Dependencies first: this layer stays cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/simulator ./cmd/simulator

# distroless/static: no shell or package manager, includes CA certs (for TLS brokers), runs as non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/simulator /app/simulator
USER nonroot:nonroot
ENTRYPOINT ["/app/simulator"]
