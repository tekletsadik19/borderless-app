# Multi-stage build shared by every backend service. Copy this file
# into a new service directory unchanged unless the service needs
# extra build steps (e.g. embedding assets).
#
# Build context must be the repo root, e.g.:
#   docker build -f backend/services/service-template/Dockerfile \
#     --build-arg SERVICE=service-template -t borderless/service-template .

FROM golang:1.25-alpine AS build
ARG SERVICE
WORKDIR /src

# Cache module downloads across services by copying the whole go.work
# workspace before service-specific source.
COPY backend/go.work backend/go.work.sum* ./backend/
COPY backend/libs ./backend/libs
COPY backend/services/${SERVICE} ./backend/services/${SERVICE}

WORKDIR /src/backend/services/${SERVICE}
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/service .

# Distroless runtime: no shell, no package manager, minimal attack
# surface — required for a service handling financial data.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/service /service
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/service"]
