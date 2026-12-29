FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /wirewatch .

FROM docker.io/library/alpine:3.23
COPY --from=build /wirewatch /usr/local/bin/wirewatch
COPY LICENSE THIRD_PARTY.md licenses /usr/share/doc/wirewatch/
VOLUME /data
EXPOSE 8080
CMD ["/usr/local/bin/wirewatch"]
