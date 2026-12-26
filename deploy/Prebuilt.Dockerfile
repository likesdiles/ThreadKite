# Offline relay build for the Mac setup assistant. The release contains
# only the two Linux executables and the relay deployment files.
FROM scratch
ARG TARGETARCH
COPY --chmod=0555 bin/threadline-${TARGETARCH} /threadline
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/threadline","-relay-server","-bind","0.0.0.0","-port","8080"]
