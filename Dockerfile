FROM golang:1.27.4-trixie AS builder

ENV CGO_ENABLED=1

WORKDIR /app

COPY . .

RUN go build -o gaig .

FROM debian:trixie-slim

WORKDIR /app

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
       ca-certificates \
       tzdata \
    && rm -rf /var/lib/apt/lists/*

ENV TZ=Asia/Shanghai

COPY --from=builder /app/gaig .

CMD ["./gaig"]