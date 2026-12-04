# Linux x86_64 AppImage build and verification toolchain container (T-PKG-13, REQ-PKG-014).
# Uses pinned AppImage/appimagetool v1.9.1 and AppImage/type2-runtime 20251108 (both verified
# by SHA-256) plus Debian 12's libffi.so.8 (glibc 2.36 baseline) so the resulting AppImage
# builds offline and runs on minimal Linux systems without libffi8.
FROM debian:bookworm-slim
ARG APPIMAGETOOL_VERSION=1.9.1
ARG APPIMAGETOOL_SHA256=ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0
ARG RUNTIME_VERSION=20251108
ARG RUNTIME_SHA256=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      ca-certificates curl desktop-file-utils file squashfs-tools binutils libffi8 \
    && rm -rf /var/lib/apt/lists/* \
    && curl -fsSL -o /tmp/appimagetool.AppImage \
      "https://github.com/AppImage/appimagetool/releases/download/${APPIMAGETOOL_VERSION}/appimagetool-x86_64.AppImage" \
    && echo "${APPIMAGETOOL_SHA256}  /tmp/appimagetool.AppImage" | sha256sum -c - \
    && chmod +x /tmp/appimagetool.AppImage \
    && cd /opt && /tmp/appimagetool.AppImage --appimage-extract >/dev/null \
    && mv /opt/squashfs-root /opt/appimagetool \
    && ln -s /opt/appimagetool/AppRun /usr/local/bin/appimagetool \
    && rm -f /tmp/appimagetool.AppImage \
    && curl -fsSL -o /opt/appimagetool/runtime-x86_64 \
      "https://github.com/AppImage/type2-runtime/releases/download/${RUNTIME_VERSION}/runtime-x86_64" \
    && echo "${RUNTIME_SHA256}  /opt/appimagetool/runtime-x86_64" | sha256sum -c -
