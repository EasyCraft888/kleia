#!/bin/sh
# Downloads MODEL_URL to MODEL_FILE once and checks it against MODEL_SHA256
# (the embedding-model service of compose.yaml). A file already there with
# the right sum is kept; a wrong one is downloaded again.
set -eu

if [ -f "$MODEL_FILE" ] && echo "$MODEL_SHA256  $MODEL_FILE" | sha256sum -c -s; then
	echo "model present: $MODEL_FILE"
	exit 0
fi
rm -f "$MODEL_FILE"
# A stalled transfer (under 1 KB/s for 2 minutes) is retried, then fails:
# never a download that waits forever (a network MTU above the VM's drops
# the large packets silently).
curl -fL --retry 5 --connect-timeout 30 --speed-limit 1024 --speed-time 120 \
	-o "$MODEL_FILE.part" "$MODEL_URL"
echo "$MODEL_SHA256  $MODEL_FILE.part" | sha256sum -c
mv "$MODEL_FILE.part" "$MODEL_FILE"
echo "model downloaded: $MODEL_FILE"
