FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /api ./cmd/api

FROM alpine:3
RUN apk add --no-cache ca-certificates && adduser -D app
USER app
COPY --from=build /api /api
EXPOSE 8080
CMD ["/api"]
