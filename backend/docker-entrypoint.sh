#!/bin/sh
set -eu

# Docker creates missing bind-mount directories as root, but the server runs as
# the unprivileged `app` user. When started as root, repair /data ownership and
# drop privileges before exec'ing the server.
if [ "$(id -u)" = "0" ]; then
    mkdir -p /data
    chown -R app:app /data 2>/dev/null || true
    if ! su-exec app test -w /data; then
        echo "entrypoint: warning: /data is not writable by the app user; database startup will fail" >&2
    fi
    exec su-exec app "$@"
fi

exec "$@"
