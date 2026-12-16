#!/bin/bash
# Regenerates the golden reports from CTP's own JUnit writer.
#   gen.sh <CTP_HOME>    (a cubrid-testtools CTP directory at develop, JDK 8 in JAVA_HOME)
set -euo pipefail
ctp=$1
here=$(cd "$(dirname "$0")" && pwd)
cp="$ctp/common/lib/cubridqa-common.jar:$ctp/common/lib/txw2-20110809.jar"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
"$JAVA_HOME/bin/javac" -nowarn -d "$tmp" -cp "$cp" "$here/Golden.java"
HOSTNAME=goldenhost "$JAVA_HOME/bin/java" -cp "$cp:$tmp" Golden "$here"
