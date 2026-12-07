FROM golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=
RUN v="${VERSION:-$(cat VERSION)}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${v}" -o /out/ss-server ./cmd/ss-server
RUN mkdir -p /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.licenses="FSL-1.1-ALv2"
COPY --from=build /out/ss-server /ss-server
COPY --from=build /src/LICENSE.md /src/THIRD_PARTY_NOTICES /licenses/
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
VOLUME ["/data"]
ENV SS_DATA=/data
EXPOSE 8443 8444 8445
ENTRYPOINT ["/ss-server"]
CMD ["serve"]
