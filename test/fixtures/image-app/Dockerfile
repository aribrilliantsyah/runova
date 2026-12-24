# Small non-root image app for test/e2e/image.sh: writes to /data and listens on $PORT.
# No RUN step, so it also builds for --platform linux/arm64 without emulation.
FROM busybox:1.36
ARG VERSION=1
ENV VERSION=$VERSION PORT=8080
USER 10001
CMD ["sh", "-c", "echo \"image $VERSION\" > /data/index.html && exec httpd -f -p \"$PORT\" -h /data"]
