#!/usr/bin/env bash
# Explicit operator build command; never called by a normal service build/start.
set -euo pipefail

if [[ "${VERCEL_ENV:-}" != production || "${VERCEL_PROJECT_ID:-}" != prj_jC1eRUJ0CHZvHp7Eej3AUAS4yUq7 ]]; then
  echo "Migration requires the reviewed production project." >&2
  exit 1
fi

task_expected_host="my-context-protocol-production-countablenewt.aws-us-east-2.turso.io"
case "${TURSO_DATABASE_URL:-}" in
  "libsql://$task_expected_host"|"libsql://$task_expected_host/"|"https://$task_expected_host"|"https://$task_expected_host/") ;;
  *) echo "Migration database target does not match the reviewed production host." >&2; exit 1 ;;
esac

task_repository_root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$task_repository_root/services/go"
go run ./cmd/migrate
