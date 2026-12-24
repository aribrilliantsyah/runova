# Image whose entrypoint switches user with su-exec, like 9router. Under Runova's non-root
# container it fails until the Perintah start replaces the entrypoint.
FROM alpine:3.20
RUN apk add --no-cache su-exec busybox-extras \
 && printf '#!/bin/sh\nexec su-exec 1000:1000 "$@"\n' > /entrypoint.sh \
 && chmod +x /entrypoint.sh
ENV PORT=8080
ENTRYPOINT ["/entrypoint.sh"]
CMD ["sh", "-c", "exec httpd -f -p \"$PORT\" -h /tmp"]
