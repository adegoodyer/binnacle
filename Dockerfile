# binnacle - one Go binary with its templates, CSS, JavaScript and fonts embedded. Nothing environment-specific is
# baked in: settings come from the environment at runtime.
#
# The build stage runs on the build machine's own platform (BUILDPLATFORM) and cross-compiles for the target, so the
# asset build - with its Tailwind CLI download - runs once and natively, even for a multi-arch image.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build

WORKDIR /src

# Tailwind's musl build links the C++ runtime, which Alpine leaves out (build stage only - none of it ships)
RUN apk add --no-cache libstdc++ libgcc

# dependencies first, so a code change does not re-download modules
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

# the assets: Tailwind's CSS (the pinned CLI, checked against its sha256) and the esbuild bundle, fingerprinted into
# web/static/dist - the same command as task build, no Node
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/src/.bin \
    go run ./cmd/build

# the release and commit are stamped in by the build (a release tag, or the commit for a branch build)
ARG RELEASE=dev
ARG COMMIT=unknown
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X main.release=${RELEASE} -X main.commit=${COMMIT}" -o /out/binnacle ./cmd/binnacle && mkdir -p /out/data

# runtime: distroless static, non-root (65532) - no shell, no package manager. Nothing is written to disk
# except the scratch pads and the beacons, when BINNACLE_DATA_DIR names a folder for them
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/binnacle /binnacle
# an empty folder for BINNACLE_DATA_DIR: a new Docker volume mounted here takes its owner, so binnacle can write to it
COPY --from=build --chown=65532:65532 /out/data /var/lib/binnacle

USER 65532:65532
EXPOSE 8080

ENTRYPOINT ["/binnacle"]
CMD ["serve"]
