# binnacle - one Go binary with its templates and assets embedded. Nothing environment-specific is baked in:
# settings come from the environment at runtime.
FROM golang:1.27-alpine AS build

WORKDIR /src

# dependencies first, so a code change does not re-download modules
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

# the release and commit are stamped in by the build (a release tag, or the commit for a branch build)
ARG RELEASE=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.release=${RELEASE} -X main.commit=${COMMIT}" \
      -o /out/binnacle ./cmd/binnacle

# runtime: distroless static, non-root (65532) - no shell, no package manager; nothing is written to disk
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/binnacle /binnacle

USER 65532:65532
EXPOSE 8080

ENTRYPOINT ["/binnacle"]
CMD ["serve"]
