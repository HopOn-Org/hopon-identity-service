FROM golang:1.27.3-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/identity-service ./cmd/api

FROM alpine:3.23 AS runtime

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 hopon \
    && adduser -S -D -H -u 10001 -G hopon hopon

WORKDIR /app
COPY --from=build /out/identity-service /app/identity-service

USER hopon:hopon
EXPOSE 8081
ENTRYPOINT ["/app/identity-service"]
