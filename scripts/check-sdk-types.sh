#!/usr/bin/env bash
# Checks that the JS SDKs' emitted .d.ts files compile for consumers on older
# TypeScript majors, with lib checking on so errors in our declarations show.
# The SDKs must be built first (npm test builds them). Usage:
#   scripts/check-sdk-types.sh 5.9.3 6.0.3
set -euo pipefail
cd "$(dirname "$0")/.."
dir=$(mktemp -d .sdk-types.XXXXXX)
trap 'rm -rf "$dir"' EXIT
cat > "$dir/consumer.mts" <<'TS'
import * as node from '@openconsentry/node'
import * as react from '@openconsentry/react'
import * as reactClient from '@openconsentry/react/client'
import * as native from '@openconsentry/react-native'
export const all = [node, react, reactClient, native]
TS
for v in "$@"; do
  for res in bundler node16; do
    mod=esnext; [ "$res" = node16 ] && mod=node16
    have=$(npx --yes -p "typescript@$v" tsc --version)
    [ "$have" = "Version $v" ] || { echo "wanted TypeScript $v, got: $have"; exit 1; }
    echo "TypeScript $v, moduleResolution $res"
    npx --yes -p "typescript@$v" tsc --noEmit --strict --skipLibCheck false \
      --target es2022 --module "$mod" --moduleResolution "$res" --jsx react-jsx "$dir/consumer.mts"
  done
done
