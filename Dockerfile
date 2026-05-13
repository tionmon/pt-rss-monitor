FROM golang:1.25-alpine AS builder

WORKDIR /src
COPY . .
RUN go mod tidy && go build -o /out/pt-rss-monitor ./cmd/server

FROM alpine:3.20

WORKDIR /app
COPY --from=builder /out/pt-rss-monitor /app/pt-rss-monitor
COPY static /app/static
COPY data /app/data

ENV FLASK_PORT=5000
EXPOSE 5000

CMD ["/app/pt-rss-monitor"]
