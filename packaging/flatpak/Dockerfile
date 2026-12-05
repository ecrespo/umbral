# Flatpak bundle build and AppStream validation toolchain container (T-PKG-11, REQ-PKG-012).
FROM debian:bookworm-slim
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      flatpak ostree appstream desktop-file-utils binutils ca-certificates libffi8 librsvg2-common \
    && rm -rf /var/lib/apt/lists/*
