#!/bin/sh
set -eu
APP_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$APP_ROOT"

# Only stop this user's exact application process name, across release folders.
if old_pids=$(pgrep -u "$(id -u)" -x lypit-studio); then
  echo "正在停止旧的映序进程…"
  for pid in $old_pids; do
    if ! kill -TERM "$pid" 2>/dev/null && kill -0 "$pid" 2>/dev/null; then
      echo "无法停止旧进程 $pid，请关闭旧程序后重试。" >&2
      exit 1
    fi
  done
  attempts=0
  while :; do
    running=0
    for pid in $old_pids; do
      if kill -0 "$pid" 2>/dev/null; then running=1; fi
    done
    if [ "$running" -eq 0 ]; then break; fi
    if [ "$attempts" -ge 30 ]; then
      echo "旧进程尚未退出，已停止启动。请关闭旧程序后重试。" >&2
      exit 1
    fi
    sleep 1
    attempts=$((attempts + 1))
  done
else
  status=$?
  if [ "$status" -ne 1 ]; then
    echo "无法检查旧进程，已停止启动。" >&2
    exit 1
  fi
fi

exec "$APP_ROOT/lypit-studio" -root "$APP_ROOT" -user-data -open-browser "$@"
