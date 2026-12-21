FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -ldflags="-s -w" -o /devpulse ./cmd/devpulse

FROM alpine:3.20
RUN adduser -D -u 10001 app
USER app
COPY --from=build /devpulse /devpulse
EXPOSE 8080
ENTRYPOINT ["/devpulse"]
