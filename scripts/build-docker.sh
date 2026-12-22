#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
IMAGE_TAG=${1:-openai-mcp:latest}

docker build \
  --file "$ROOT_DIR/Dockerfile" \
  --tag "$IMAGE_TAG" \
  "$ROOT_DIR"

printf 'Built image: %s\n' "$IMAGE_TAG"
