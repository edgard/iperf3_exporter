FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
ARG TARGETPLATFORM
ARG TARGETARCH
ARG VERSION=dev
RUN apk add --no-cache iperf3 && iperf3 --version
COPY $TARGETPLATFORM/iperf3_exporter /iperf3_exporter
LABEL org.opencontainers.image.ref.name="${VERSION}-${TARGETARCH}"
USER nobody:nobody
ENTRYPOINT ["/iperf3_exporter"]
