#!/bin/sh
set -eu
image_name="${1:-legal-translation-go:benzhi}"
docker build -f benzhi.Dockerfile -t "$image_name" .
