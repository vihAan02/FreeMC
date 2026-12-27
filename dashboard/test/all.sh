#!/bin/bash
# Every suite at once, each on a machine of its own.
cd "$(dirname "$0")/.."
run() { BOX=$1 BASE=http://127.0.0.1:$2/api/relay timeout 400 python3 "test/$3.py" >"/tmp/$3.out" 2>&1; echo "== $3: exit $?"; grep -vE '^ok' "/tmp/$3.out"; }
run t1 4001 features & run t2 4002 mods & run t3 4003 backups & run t4 4004 attacks & run t5 4005 root & wait
