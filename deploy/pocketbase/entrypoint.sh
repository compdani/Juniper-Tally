#!/bin/sh
set -eu

# `serve` gets the container defaults; extra flags (for example a different
# --http) follow them, so they are added rather than silently replacing the
# data dir, --dev=false and the settings encryption key.
if [ "$#" -ge 1 ] && [ "$1" = serve ]; then
    shift
    set -- serve --http=0.0.0.0:8090 \
        "--dir=${RAILWAY_VOLUME_MOUNT_PATH:-/pb/pb_data}" --dev=false \
        --encryptionEnv=LINELEDGER_PB_SETTINGS_KEY "$@"
fi

exec /pb/pocketbase "$@"
