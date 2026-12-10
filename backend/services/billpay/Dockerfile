# Multi-stage build shared by every backend service. Copy this file
# into a new service directory unchanged unless the service needs
# extra build steps (e.g. embedding assets).
#
# Build context must be the repo root, e.g.:
#   docker build -f backend/services/service-template/Dockerfile \
#     --build-arg SERVICE=service-template -t borderless/service-template .

FROM golang:1.26-alpine AS build
ARG SERVICE
WORKDIR /src

# GOWORK=off: without it, Go walks up from WORKDIR looking for
# backend/go.work and, if found, tries to load *every* module it
# lists — including services we deliberately don't copy into this
# image. With it off, the build uses only this service's own go.mod
# and its "replace ... => ../../X" directives, which is exactly the
# libs/ and gen/go/ this Dockerfile copies in and nothing else — a
# real single-service build, not the whole monorepo.
ENV GOWORK=off

# backend/gen/go (generated proto code) is copied unconditionally
# since most services will eventually depend on it for their gRPC
# surface — an unused copy costs nothing.
COPY backend/libs ./backend/libs
COPY backend/gen/go ./backend/gen/go
COPY backend/services/${SERVICE} ./backend/services/${SERVICE}

WORKDIR /src/backend/services/${SERVICE}
RUN CGO_ENABLED=0 GOOS=linux go build -mod=mod -trimpath -ldflags="-s -w" -o /out/service .

# Distroless runtime: no shell, no package manager, minimal attack
# surface — required for a service handling financial data.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/service /service
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/service"]
