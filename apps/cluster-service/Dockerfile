FROM golang:1.23 AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o cluster-service .

FROM gcr.io/distroless/static-debian12

COPY --from=builder /app/cluster-service /cluster-service

EXPOSE 9080

ENTRYPOINT ["/cluster-service"]
