# dpod — dproxy Proof of Deployment
# Build a fully static binary, ship it on scratch. The web assets are
# embedded in the binary (go:embed), so the final image is just one file.

FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod ./
COPY main.go ./
COPY web ./web
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags "-s -w -X main.Version=${VERSION}" \
      -o /dpod .

FROM scratch
COPY --from=build /dpod /dpod
ENV DPOD_LISTEN=:8080
EXPOSE 8080
ENTRYPOINT ["/dpod"]
