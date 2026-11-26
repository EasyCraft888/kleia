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
curl -fL --retry 3 -o "$MODEL_FILE.part" "$MODEL_URL"
echo "$MODEL_SHA256  $MODEL_FILE.part" | sha256sum -c
mv "$MODEL_FILE.part" "$MODEL_FILE"
echo "model downloaded: $MODEL_FILE"
