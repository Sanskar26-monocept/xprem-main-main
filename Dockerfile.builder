# The server image with what server-side builds (`eoas build --remote`) need:
# a JDK, Node and the Android SDK. Use it instead of ./Dockerfile on the host
# that should build, and set BUILD_SERVER_ENABLED=true. It is Debian based
# because Android's aapt2 is a glibc binary and does not run on Alpine.
#
#   docker build -f Dockerfile.builder -t xprem-builder .
#   docker run -e BUILD_SERVER_ENABLED=true -v xprem-build-cache:/build/cache ... xprem-builder
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS dashboard-builder
WORKDIR /app/apps/dashboard
COPY apps/dashboard/package.json apps/dashboard/package-lock.json ./
RUN npm ci
COPY apps/dashboard ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS builder
ARG TARGETARCH
ARG VERSION=development
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY ee ./ee
COPY keys ./keys
COPY config ./config
COPY updates ./updates
RUN GOOS=linux GOARCH=${TARGETARCH} go build \
    -ldflags "-X xprem/internal/version.Version=${VERSION}" \
    -o main ./cmd/api

FROM node:24-bookworm-slim
# Android's command line tools; bump when Google retires the pinned build.
ARG ANDROID_CMDLINE_TOOLS=11076708
ENV ANDROID_HOME=/opt/android-sdk \
    ANDROID_SDK_ROOT=/opt/android-sdk \
    JAVA_HOME=/usr/lib/jvm/java-17-openjdk-amd64 \
    BUILD_WORK_DIR=/build/work \
    BUILD_CACHE_DIR=/build/cache
ENV PATH=${PATH}:${JAVA_HOME}/bin:${ANDROID_HOME}/cmdline-tools/latest/bin:${ANDROID_HOME}/platform-tools

RUN apt-get update && apt-get install -y --no-install-recommends \
        openjdk-17-jdk-headless git unzip curl ca-certificates bash \
    && rm -rf /var/lib/apt/lists/* \
    && npm install -g bun pnpm yarn \
    && groupadd -r -g 101 ota && useradd -r -u 100 -g ota -m ota \
    && mkdir -p /app/updates /build/work /build/cache "${ANDROID_HOME}/cmdline-tools" \
    && curl -fsSL -o /tmp/cmdline-tools.zip "https://dl.google.com/android/repository/commandlinetools-linux-${ANDROID_CMDLINE_TOOLS}_latest.zip" \
    && unzip -q /tmp/cmdline-tools.zip -d "${ANDROID_HOME}/cmdline-tools" \
    && mv "${ANDROID_HOME}/cmdline-tools/cmdline-tools" "${ANDROID_HOME}/cmdline-tools/latest" \
    && rm /tmp/cmdline-tools.zip \
    && yes | sdkmanager --licenses > /dev/null \
    && sdkmanager "platform-tools" \
    && chown -R ota:ota /app/updates /build "${ANDROID_HOME}"

WORKDIR /app
COPY --from=builder /app/main /app/main
COPY --from=dashboard-builder /app/apps/dashboard/dist /app/apps/dashboard/dist
USER 100:101
EXPOSE 3000
# Gradle downloads the platform, build-tools and NDK a project asks for on its
# first build (the licenses are accepted above); /build/cache keeps them, and
# the npm and Gradle caches, between builds, so mount a volume there.
VOLUME ["/build/cache"]
CMD ["/app/main"]
