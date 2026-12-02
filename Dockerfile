FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build

WORKDIR /app

COPY backend/go.mod backend/go.sum ./

RUN go mod download

COPY backend/cmd ./cmd
COPY backend/internal ./internal

ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -o /server ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates
WORKDIR /app/backend
COPY --from=build /server /app/server
COPY backend/config.yaml ./config.yaml
COPY frontend/static /app/frontend/static
COPY frontend/templates /app/frontend/templates

ENV CONFIG_PATH=/app/backend/config.yaml
ENV FRONTEND_DIR=/app/frontend

EXPOSE 8080

CMD ["/app/server"]
