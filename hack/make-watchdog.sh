#!/bin/env bash

make_cmd=$@

log_path=$(mktemp)
trap "rm -f $log_path" EXIT

set -o pipefail
make $make_cmd |& tee $log_path &
set +o pipefail
make_pid=$(jobs -p)

if tail --pid $make_pid -f $log_path | grep -q -F '*** Waiting for unfinished jobs....'; then
  sub_pids=$(ps -eopid=,ppid= | awk "\$2==\"$make_pid\" {print \$1}")
  [ -n "$sub_pids" ] && kill $sub_pids
  exit 1
fi

wait $make_pid
