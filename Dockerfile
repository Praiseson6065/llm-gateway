# ==================================================================
# Multi-stage Dockerfile for the LLM Gateway
# ==================================================================
# WHY MULTI-STAGE?
# A Go development image is ~1GB (includes compiler, toolchain, etc.)
# The compiled binary is ~15MB. Multi-stage builds let us:
#   1. Use a fat image to BUILD the binary
#   2. Copy just the binary into a tiny runtime image (~10MB)
# Result: ~25MB final image instead of ~1GB. Faster deploys, less attack surface.

# ==================================================================
# Stage 1: BUILD
# ==================================================================
# We use the official Go image which includes the Go compiler.
# "AS builder" names this stage so we can reference it later.
FROM golang:1.23-alpine AS builder

# Install git — needed to download Go modules from GitHub
RUN apk add --no-cache git

# Set the working directory inside the container
WORKDIR /app

# Copy go.mod and go.sum FIRST, then download dependencies.
# WHY? Docker caches each layer. If go.mod hasn't changed,
# Docker reuses the cached dependency layer — much faster builds!
COPY go.mod go.sum ./
RUN go mod download

# Now copy the rest of the source code
COPY . .

# Build the binary:
#   CGO_ENABLED=0  → static binary (no C library dependencies)
#   -o gateway     → name the output binary "gateway"
#   ./cmd/gateway/ → build the package in cmd/gateway/
RUN CGO_ENABLED=0 GOOS=linux go build -o gateway ./cmd/gateway/

# ==================================================================
# Stage 2: RUNTIME
# ==================================================================
# alpine is a minimal Linux distribution (~5MB).
# We don't need Go, git, or any build tools — just the binary.
FROM alpine:3.19

# Install CA certificates — needed for HTTPS calls to LLM APIs
RUN apk --no-cache add ca-certificates

WORKDIR /app

# Copy ONLY the compiled binary from the builder stage
COPY --from=builder /app/gateway .

# Copy the config file
COPY --from=builder /app/config ./config

# Expose the port the gateway listens on
EXPOSE 8080

# Run the binary
# Using ENTRYPOINT (not CMD) because this container has one purpose
ENTRYPOINT ["./gateway"]
