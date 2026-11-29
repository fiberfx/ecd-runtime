# ecr-lake rung 1: the door's image. The build context is lake/ (git archive HEAD:lake). The build needs the
# network (proxy.golang.org, go.duckdb.org, extensions.duckdb.org, Debian); the rows run with none (README.md).
# LAKE_TESTS=skip leaves out go vet and go test; only rows/plant.sh passes it, so a planted defect reaches the rows.

FROM golang:1.27.4-bookworm AS build
ARG LAKE_TESTS=run
ENV GOWORK=off GOFLAGS=-mod=readonly CGO_ENABLED=1 GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
COPY fixture/go.mod fixture/go.sum fixture/
# Three tries each: the box's build network drops TLS handshakes to proxy.golang.org now and then.
RUN for i in 1 2 3; do go mod download && exit 0; sleep 5; done; exit 1
RUN cd fixture && for i in 1 2 3; do go mod download && exit 0; sleep 5; done; exit 1
COPY . .
RUN go build -trimpath -o /out/ecr-lake ./cmd/ecr-lake \
 && /out/ecr-lake install-extensions /srv/lake/extensions
RUN if [ "$LAKE_TESTS" != skip ]; then \
      go vet ./... && LAKE_TEST_EXTENSIONS=/srv/lake/extensions go test -count=1 ./... \
      && cd fixture && go vet ./... && go test -count=1 ./... ; \
    fi
RUN cd fixture && go run . /srv/lake \
 && chmod 0444 /srv/lake/store.db /srv/lake/store.manifest.json

FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin lake
COPY --from=build /out/ecr-lake /usr/local/bin/ecr-lake
COPY --from=build /srv/lake /srv/lake
ENV PORT=8080 LAKE_STORE=/srv/lake/store.db LAKE_EXTENSIONS=/srv/lake/extensions
USER lake
WORKDIR /tmp
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ecr-lake"]
CMD ["serve"]
