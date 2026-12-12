FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
ARG TARGETPLATFORM
ARG TARGETARCH
ARG VERSION=dev
RUN apk add --no-cache iperf3 && iperf3 --version
COPY $TARGETPLATFORM/iperf3_exporter /iperf3_exporter
LABEL org.opencontainers.image.ref.name="${VERSION}-${TARGETARCH}"
USER nobody:nobody
ENTRYPOINT ["/iperf3_exporter"]
