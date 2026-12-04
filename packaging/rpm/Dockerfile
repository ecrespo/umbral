# Fedora RPM build and verification toolchain container (T-PKG-10, REQ-PKG-011).
FROM fedora:41
RUN dnf install -y --setopt=install_weak_deps=False \
      rpm-build rpmdevtools cpio binutils findutils diffutils desktop-file-utils \
    && dnf clean all
