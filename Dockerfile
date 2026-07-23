FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /chiral-recall .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /chiral-recall /usr/local/bin/
EXPOSE 9000
ENTRYPOINT ["/usr/local/bin/chiral-recall"]
