#!/bin/bash
set -e; cd "$(dirname "$0")/.."
sh build.sh
rm -rf /tmp/standin && mkdir -p /tmp/standin && JAVA_TOOL_OPTIONS= javac --release 21 -d /tmp/standin test/StandIn.java 2>/dev/null
printf 'Main-Class: StandIn\n' > /tmp/standin/m.txt && (cd /tmp/standin && JAVA_TOOL_OPTIONS= jar cfm standin.jar m.txt *.class)
