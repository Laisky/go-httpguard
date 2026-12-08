FROM golang:1.27.4-alpine3.24 AS gobin

RUN apk upgrade --no-cache && apk add --no-cache ca-certificates git
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -mod=readonly -o /app/main ./entrypoints

FROM alpine:3.25.0
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates
COPY --from=gobin /app/main go-httpguard
ENTRYPOINT ["./go-httpguard"]
