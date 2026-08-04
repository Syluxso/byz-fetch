#!/bin/bash
set -euo pipefail
export PORT="${PORT:-8104}"
export BIND="${BIND:-127.0.0.1}"
export IAM_JWKS_URL="${IAM_JWKS_URL:-https://iam.byzantineapp.dev/.well-known/jwks.json}"
export FETCH_TIMEOUT_SEC="${FETCH_TIMEOUT_SEC:-15}"
export FETCH_MAX_BYTES="${FETCH_MAX_BYTES:-2000000}"
export FETCH_DEFAULT_MAX_CHARS="${FETCH_DEFAULT_MAX_CHARS:-12000}"
export KAFKA_BOOTSTRAP="${KAFKA_BOOTSTRAP:-127.0.0.1:9092}"
export KAFKA_ENABLED="${KAFKA_ENABLED:-true}"
export KAFKA_TOPIC_FETCH="${KAFKA_TOPIC_FETCH:-byz.fetch.request}"

exec /opt/services/byz-fetch/byz-fetch
