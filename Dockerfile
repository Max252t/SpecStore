FROM golang:1.26.3-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /specstore ./cmd/server

FROM alpine:3.23
RUN adduser -D -H app
COPY --from=build /specstore /usr/local/bin/specstore
USER app
EXPOSE 8080
ENTRYPOINT ["specstore"]
