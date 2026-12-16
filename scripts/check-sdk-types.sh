#!/usr/bin/env bash
# Checks that the JS SDKs' emitted .d.ts files compile for consumers on older
# TypeScript majors, with lib checking on so errors in our declarations show.
# Two consumers, as in real apps: a web app (DOM lib) using the node and react
# packages, and a React Native app (no DOM lib) using react-native.
# The SDKs must be built first (npm test builds them). Usage:
#   scripts/check-sdk-types.sh 5.9.3 6.0.3
set -euo pipefail
cd "$(dirname "$0")/.."
dir=$(mktemp -d .sdk-types.XXXXXX)
trap 'rm -rf "$dir"' EXIT
mkdir "$dir/web" "$dir/native"
cat > "$dir/web/consumer.mts" <<'TS'
import * as node from '@openconsentry/node'
import * as react from '@openconsentry/react'
import * as reactClient from '@openconsentry/react/client'
export const all = [node, react, reactClient]
TS
cat > "$dir/native/consumer.mts" <<'TS'
import * as native from '@openconsentry/react-native'
export const all = [native]
TS
config() { # dir lib moduleResolution
  local module=esnext; [ "$3" = node16 ] && module=node16
  cat > "$1/tsconfig.json" <<JSON
{ "compilerOptions": { "noEmit": true, "strict": true, "skipLibCheck": false,
  "target": "es2022", "lib": $2, "module": "$module", "moduleResolution": "$3",
  "jsx": "react-jsx", "types": [] }, "files": ["consumer.mts"] }
JSON
}
for v in "$@"; do
  have=$(npx --yes -p "typescript@$v" tsc --version)
  [ "$have" = "Version $v" ] || { echo "wanted TypeScript $v, got: $have"; exit 1; }
  for res in bundler node16; do
    config "$dir/web" '["es2022", "dom", "dom.iterable"]' "$res"
    config "$dir/native" '["es2022"]' "$res"
    for c in web native; do
      echo "TypeScript $v, $c consumer, moduleResolution $res"
      npx --yes -p "typescript@$v" tsc -p "$dir/$c"
    done
  done
done
