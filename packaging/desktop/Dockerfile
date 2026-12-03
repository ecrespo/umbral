# Pure-Go Fyne v2 desktop build environment (ADR-0003, T-FYN-01).
# Built on Debian 12 (glibc 2.36) so the resulting binary runs across Debian stable,
# Ubuntu LTS, and Fedora (REQ-PKG-010, REQ-PKG-011), with standard OpenGL/X11/Wayland
# headers and ZERO GTK 4 / WebKitGTK 6.0 dependency.
FROM debian:bookworm-slim
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      build-essential pkg-config git ca-certificates \
      libgl1-mesa-dev xorg-dev libxkbcommon-dev libwayland-dev \
      libgl1-mesa-dri xvfb xauth x11-utils \
    && rm -rf /var/lib/apt/lists/*
