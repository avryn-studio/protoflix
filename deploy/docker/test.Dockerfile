# Test image: the Go toolchain plus FFmpeg/ffprobe from Debian, pinned.
# Used by server/scripts/check.sh --full for media tests (Linux, real
# signals, reproducible ffprobe output). Not a runtime image.
FROM golang:1.27
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg=7:7.1.5-0+deb13u1 \
 && rm -rf /var/lib/apt/lists/*
