# Linux x86_64/aarch64 AppImage build and verification toolchain container (T-PKG-13, T-PKG-16, REQ-PKG-014, REQ-PKG-017).
# Uses pinned AppImage/appimagetool v1.9.1 and AppImage/type2-runtime 20251108 (both verified
# by SHA-256) plus Debian 12's libffi.so.8 (glibc 2.36 baseline) so the resulting AppImage
# builds offline and runs on minimal Linux systems without libffi8.
FROM debian:bookworm-slim
ARG APPIMAGETOOL_VERSION=1.9.1
ARG APPIMAGETOOL_SHA256_X86_64=ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0
ARG APPIMAGETOOL_SHA256_AARCH64=f0837e7448a0c1e4e650a93bb3e85802546e60654ef287576f46c71c126a9158
ARG RUNTIME_VERSION=20251108
ARG RUNTIME_SHA256_X86_64=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
ARG RUNTIME_SHA256_AARCH64=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444
RUN set -eu; \
    arch="$(uname -m)"; \
    case "$arch" in \
      x86_64)  tool_sha="${APPIMAGETOOL_SHA256_X86_64}";  rt_sha="${RUNTIME_SHA256_X86_64}" ;; \
      aarch64) tool_sha="${APPIMAGETOOL_SHA256_AARCH64}"; rt_sha="${RUNTIME_SHA256_AARCH64}" ;; \
      *) echo "unsupported AppImage architecture: $arch" >&2; exit 1 ;; \
    esac; \
    apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      ca-certificates curl desktop-file-utils file squashfs-tools binutils libffi8; \
    rm -rf /var/lib/apt/lists/*; \
    curl -fsSL -o /tmp/appimagetool.AppImage \
      "https://github.com/AppImage/appimagetool/releases/download/${APPIMAGETOOL_VERSION}/appimagetool-${arch}.AppImage"; \
    echo "${tool_sha}  /tmp/appimagetool.AppImage" | sha256sum -c -; \
    chmod +x /tmp/appimagetool.AppImage; \
    cd /opt && /tmp/appimagetool.AppImage --appimage-extract >/dev/null; \
    mv /opt/squashfs-root /opt/appimagetool; \
    ln -s /opt/appimagetool/AppRun /usr/local/bin/appimagetool; \
    rm -f /tmp/appimagetool.AppImage; \
    curl -fsSL -o "/opt/appimagetool/runtime-${arch}" \
      "https://github.com/AppImage/type2-runtime/releases/download/${RUNTIME_VERSION}/runtime-${arch}"; \
    echo "${rt_sha}  /opt/appimagetool/runtime-${arch}" | sha256sum -c -
