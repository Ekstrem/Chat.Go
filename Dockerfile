FROM golang:1.23-alpine AS builder

RUN apk add --no-cache git

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /chat-api ./cmd/chat/

FROM alpine:3.19

RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /chat-api /chat-api

ARG DEPLOYMENT_PROFILE=Single
ENV DEPLOYMENT_ROLE=All
ENV SERVER_PORT=8080

EXPOSE 8080

ENTRYPOINT ["/chat-api"]
