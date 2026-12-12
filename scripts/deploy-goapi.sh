#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

ENV_FILE="$ROOT_DIR/.env.deploy"

# Pre-scan --env-file so it loads before CLI overrides are parsed
ARGS=("$@")
for ((i = 0; i < ${#ARGS[@]}; i++)); do
  if [[ "${ARGS[$i]}" == "--env-file" ]]; then
    if ((i + 1 >= ${#ARGS[@]})); then
      echo "Error: missing value for --env-file" >&2
      exit 1
    fi
    ENV_FILE="${ARGS[$((i + 1))]}"
    if [[ "$ENV_FILE" != /* ]]; then
      ENV_FILE="$ROOT_DIR/$ENV_FILE"
    fi
    if [[ ! -f "$ENV_FILE" ]]; then
      echo "Error: env file not found: $ENV_FILE" >&2
      exit 1
    fi
  fi
done

if [[ -f "$ENV_FILE" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "$ENV_FILE"
  set +a
fi

DEPLOY_HOST="${GOAPI_DEPLOY_HOST:-}"
DEPLOY_DIR="${GOAPI_DEPLOY_DIR:-}"
TMUX_SESSION="${GOAPI_TMUX_SESSION:-nubo}"
TMUX_WINDOW="${GOAPI_TMUX_WINDOW:-backend}"
DEPLOY_PORT="${GOAPI_DEPLOY_PORT:-3006}"
GOAPI_BASE="${GOAPI_BASE_PATH:-goapi}"
RUNTIME_DIR="${GOAPI_RUNTIME_DIR:-$ROOT_DIR/dist/nubo-runtime}"
RUN_INSTALL=0
SKIP_BUILD=0
SYNC_ONLY=0

usage() {
  cat <<'EOF'
Usage: scripts/deploy-goapi.sh [options]

Build Ubuntu 22.04-compatible GOAPI runtime via ./scripts/build-ubuntu22.sh,
sync bin/goapi, lib/, and licenses/ to a remote server via rsync, optionally run
`./bin/goapi install`, and restart the backend tmux window (with automatic
rollback to bin/goapi.prev if the health check fails).

Options:
  --env-file <path>      Load deploy settings from a specific env file (default: .env.deploy)
  --host <user@host>     SSH target (or set GOAPI_DEPLOY_HOST)
  --dir <remote-dir>     Remote NUBO/GOAPI directory containing bin/goapi (or set GOAPI_DEPLOY_DIR)
  --session <name>       Remote tmux session name (default: nubo)
  --window <name>        Remote tmux window name (default: backend)
  --port <port>          Localhost port for remote health check (default: 3006)
  --base <path>          GOAPI base path for health check (default: goapi)
  --runtime-dir <dir>    Local runtime directory (default: dist/nubo-runtime)
  --install              Run `./bin/goapi install` on remote before starting the server
  --skip-build           Skip `./scripts/build-ubuntu22.sh` and sync existing runtime bundle
  --sync-only            Sync binary/lib without restarting tmux
  -h, --help             Show this help message

You can save defaults in a gitignored `.env.deploy` (or `.env.deploy.<site>`) file:
  GOAPI_DEPLOY_HOST=root@example.com
  GOAPI_DEPLOY_DIR=/var/www/nubo
  GOAPI_TMUX_SESSION=nubo
  GOAPI_TMUX_WINDOW=backend
  GOAPI_DEPLOY_PORT=3006
  GOAPI_BASE_PATH=goapi
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --env-file)
      shift 2
      ;;
    --host)
      DEPLOY_HOST="${2:?missing value for --host}"
      shift 2
      ;;
    --dir)
      DEPLOY_DIR="${2:?missing value for --dir}"
      shift 2
      ;;
    --session)
      TMUX_SESSION="${2:?missing value for --session}"
      shift 2
      ;;
    --window)
      TMUX_WINDOW="${2:?missing value for --window}"
      shift 2
      ;;
    --port)
      DEPLOY_PORT="${2:?missing value for --port}"
      shift 2
      ;;
    --base)
      GOAPI_BASE="${2:?missing value for --base}"
      shift 2
      ;;
    --runtime-dir)
      RUNTIME_DIR="${2:?missing value for --runtime-dir}"
      shift 2
      ;;
    --install)
      RUN_INSTALL=1
      shift
      ;;
    --skip-build)
      SKIP_BUILD=1
      shift
      ;;
    --sync-only)
      SYNC_ONLY=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ -z "$DEPLOY_HOST" || -z "$DEPLOY_DIR" ]]; then
  echo "Error: --host (GOAPI_DEPLOY_HOST) and --dir (GOAPI_DEPLOY_DIR) are required." >&2
  usage >&2
  exit 1
fi

for cmd in rsync ssh; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "Error: required command '$cmd' not found." >&2
    exit 1
  fi
done

if [[ "$SKIP_BUILD" -eq 0 ]]; then
  if ! command -v docker >/dev/null 2>&1; then
    echo "Error: docker is required to build the official Ubuntu 22.04 GOAPI binary via ./scripts/build-ubuntu22.sh." >&2
    exit 1
  fi
  echo "==> Building official Ubuntu 22.04 GOAPI runtime via ./scripts/build-ubuntu22.sh..."
  ./scripts/build-ubuntu22.sh \
    "${RUNTIME_DIR}/bin/goapi" \
    "${RUNTIME_DIR}/lib" \
    "${RUNTIME_DIR}/licenses/sharp-libvips"
else
  echo "==> Skipping build (--skip-build); using existing runtime in ${RUNTIME_DIR}"
fi

if [[ ! -x "${RUNTIME_DIR}/bin/goapi" ]]; then
  echo "Error: ${RUNTIME_DIR}/bin/goapi not found or not executable." >&2
  exit 1
fi

# Step 2: Sync binary, lib, and licenses to remote staging locations
echo "==> Ensuring remote directories exist on ${DEPLOY_HOST}:${DEPLOY_DIR}..."
ssh -o BatchMode=yes "$DEPLOY_HOST" "mkdir -p '${DEPLOY_DIR}/bin' '${DEPLOY_DIR}/lib' '${DEPLOY_DIR}/licenses/sharp-libvips'"

echo "==> Syncing bin/goapi to ${DEPLOY_HOST}:${DEPLOY_DIR}/bin/goapi.next via rsync..."
rsync -az --human-readable \
  "${RUNTIME_DIR}/bin/goapi" \
  "${DEPLOY_HOST}:${DEPLOY_DIR}/bin/goapi.next"

if [[ -d "${RUNTIME_DIR}/lib" ]]; then
  echo "==> Syncing lib/ to ${DEPLOY_HOST}:${DEPLOY_DIR}/lib/ via rsync..."
  rsync -az --human-readable \
    "${RUNTIME_DIR}/lib/" \
    "${DEPLOY_HOST}:${DEPLOY_DIR}/lib/"
fi

if [[ -d "${RUNTIME_DIR}/licenses/sharp-libvips" ]]; then
  echo "==> Syncing licenses/sharp-libvips/ via rsync..."
  rsync -az \
    "${RUNTIME_DIR}/licenses/sharp-libvips/" \
    "${DEPLOY_HOST}:${DEPLOY_DIR}/licenses/sharp-libvips/"
fi

if [[ "$SYNC_ONLY" -eq 1 ]]; then
  echo "==> Swapping bin/goapi on ${DEPLOY_HOST} (--sync-only, skipping tmux restart)..."
  ssh -o BatchMode=yes "$DEPLOY_HOST" bash -s -- "$DEPLOY_DIR" "$RUN_INSTALL" <<'REMOTE_SWAP'
set -euo pipefail
DEPLOY_DIR="$1"
RUN_INSTALL="$2"
cd "$DEPLOY_DIR"
chmod +x bin/goapi.next
if [[ -f bin/goapi ]]; then
  cp -a bin/goapi bin/goapi.prev
fi
mv -f bin/goapi.next bin/goapi
if [[ "$RUN_INSTALL" -eq 1 ]]; then
  echo "Running ./bin/goapi install..."
  ./bin/goapi install
fi
REMOTE_SWAP
  echo "==> Sync complete."
  exit 0
fi

# Step 3: Swap binary atomically, optionally run install, restart tmux window, health-check with auto-rollback
echo "==> Swapping bin/goapi and restarting tmux ${TMUX_SESSION}:${TMUX_WINDOW} on ${DEPLOY_HOST}..."
ssh -o BatchMode=yes "$DEPLOY_HOST" bash -s -- "$DEPLOY_DIR" "$TMUX_SESSION" "$TMUX_WINDOW" "$DEPLOY_PORT" "$GOAPI_BASE" "$RUN_INSTALL" <<'REMOTE_RESTART'
set -euo pipefail
DEPLOY_DIR="$1"
TMUX_SESSION="$2"
TMUX_WINDOW="$3"
DEPLOY_PORT="$4"
GOAPI_BASE="${5#/}"
GOAPI_BASE="${GOAPI_BASE%/}"
RUN_INSTALL="$6"

cd "$DEPLOY_DIR"

if [[ ! -f .env ]]; then
  echo "Error: ${DEPLOY_DIR}/.env not found on remote server." >&2
  exit 1
fi

stop_backend_window() {
  if tmux has-session -t "$TMUX_SESSION" 2>/dev/null; then
    local win_id
    win_id="$(tmux list-windows -t "$TMUX_SESSION" -F '#{window_id} #{window_name}' | awk -v w="$TMUX_WINDOW" '$2 == w {print $1; exit}')"
    if [[ -n "$win_id" ]]; then
      echo "Stopping existing tmux window ${TMUX_SESSION}:${TMUX_WINDOW} (${win_id})..."
      tmux send-keys -t "$win_id" C-c
      sleep 1
      tmux kill-window -t "$win_id" 2>/dev/null || true
    fi
  fi
}

NEW_WIN_ID=""

start_backend_window() {
  if ! tmux has-session -t "$TMUX_SESSION" 2>/dev/null; then
    NEW_WIN_ID="$(tmux new-session -d -P -F '#{window_id}' -s "$TMUX_SESSION" -n "$TMUX_WINDOW" -c "$DEPLOY_DIR")"
  else
    NEW_WIN_ID="$(tmux new-window -d -P -F '#{window_id}' -t "$TMUX_SESSION" -n "$TMUX_WINDOW" -c "$DEPLOY_DIR")"
  fi
  tmux send-keys -t "$NEW_WIN_ID" "./bin/goapi" C-m
}

wait_healthy() {
  for _ in $(seq 1 20); do
    local code
    code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${DEPLOY_PORT}/${GOAPI_BASE}/ready" || true)"
    if [[ "$code" == "200" ]]; then
      return 0
    fi
    code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${DEPLOY_PORT}/${GOAPI_BASE}/health" || true)"
    if [[ "$code" == "200" ]]; then
      return 0
    fi
    sleep 1
  done
  return 1
}

chmod +x bin/goapi.next
stop_backend_window

if [[ -f bin/goapi ]]; then
  cp -a bin/goapi bin/goapi.prev
fi
mv -f bin/goapi.next bin/goapi

if [[ "$RUN_INSTALL" -eq 1 ]]; then
  echo "Running ./bin/goapi install..."
  ./bin/goapi install
fi

start_backend_window

echo "Waiting for GOAPI server on http://127.0.0.1:${DEPLOY_PORT}/${GOAPI_BASE}/ready ..."
if wait_healthy; then
  echo "GOAPI is up (HTTP 200) on port ${DEPLOY_PORT}."
  exit 0
fi

echo "Error: New GOAPI binary failed health check within 20s." >&2
echo "--- Recent tmux output (${TMUX_SESSION}:${TMUX_WINDOW}) ---" >&2
tmux capture-pane -pt "${NEW_WIN_ID:-${TMUX_SESSION}:${TMUX_WINDOW}}" -S -40 >&2 || true

if [[ -f bin/goapi.prev ]]; then
  echo "Rolling back to bin/goapi.prev..." >&2
  stop_backend_window
  mv -f bin/goapi bin/goapi.failed
  mv -f bin/goapi.prev bin/goapi
  start_backend_window
  if wait_healthy; then
    echo "Rollback succeeded; previous GOAPI binary is running again." >&2
  else
    echo "Rollback also failed health check! Manual intervention required." >&2
  fi
fi
exit 1
REMOTE_RESTART

echo "==> Deploy complete!"
