#!/bin/sh
set -eu
[ "$#" = 2 ] && [ -f "$1/BMDSwitcherAPI.h" ] && [ -f "$1/BMDSwitcherAPIDispatch.cpp" ] && [ -d "$2" ] ||
  { echo 'usage: sh integrations/atem/build.sh SDK_MAC_INCLUDE_DIRECTORY AGENT_BIN_DIRECTORY' >&2; exit 2; }
src=$(cd "$(dirname "$0")" && pwd)
clang++ -std=c++17 -fobjc-arc -I"$1" "$src/read.mm" "$1/BMDSwitcherAPIDispatch.cpp" \
  -framework Foundation -framework CoreFoundation -o "$2/live-atem-read"
