#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORKSPACE="$(cd "$ROOT/.." && pwd)"
LIBMTP_DIR="$WORKSPACE/.local-build/mtp"
OUT_DIR="$ROOT/build"
APP="$OUT_DIR/Gogozune.app"
BIN="$APP/Contents/MacOS/Gogozune"
FRAMEWORKS="$APP/Contents/Frameworks"

if [[ ! -f "$LIBMTP_DIR/lib/libmtp.dylib" ]]; then
  echo "error: $LIBMTP_DIR/lib/libmtp.dylib not found. Run 'bash tools/build-local-libmtp.sh' first." >&2
  exit 1
fi

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$FRAMEWORKS" "$APP/Contents/Resources"
if [[ -f "$ROOT/assets/AppIcon.icns" ]]; then
  cp "$ROOT/assets/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
fi

cat > "$APP/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>Gogozune</string>
  <key>CFBundleDisplayName</key>
  <string>Gogozune</string>
  <key>CFBundleIdentifier</key>
  <string>dev.gogozune.app</string>
  <key>CFBundleVersion</key>
  <string>0.1.0</string>
  <key>CFBundleShortVersionString</key>
  <string>0.1.0</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleExecutable</key>
  <string>Gogozune</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>LSMinimumSystemVersion</key>
  <string>14.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

echo "Building Gogozune (CGO_ENABLED=1)..."
(cd "$ROOT" && CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o "$BIN" ./cmd/gogozune)

echo "Bundling dylibs..."
copy_dylib() {
  local src="$1"
  local base
  base="$(basename "$src")"
  if [[ -f "$src" && ! -f "$FRAMEWORKS/$base" ]]; then
    cp -L "$src" "$FRAMEWORKS/$base"
    chmod u+w "$FRAMEWORKS/$base"
    install_name_tool -id "@executable_path/../Frameworks/$base" "$FRAMEWORKS/$base"
  fi
}

copy_dylib "$LIBMTP_DIR/lib/libmtp.dylib"

# Collect non-system transitive dependencies iteratively (safe on macOS bash 3.2).
collect_deps() {
  local queue=("$BIN" "$FRAMEWORKS/libmtp.dylib")
  local idx=0
  while (( idx < ${#queue[@]} )); do
    local current="${queue[$idx]}"
    idx=$((idx + 1))
    local deps
    deps="$(otool -L "$current" | tail -n +2 | awk '{print $1}')"
    while IFS= read -r dep; do
      [[ -z "$dep" ]] && continue
      case "$dep" in
        /usr/lib/*|/System/*|@executable_path/*|@loader_path/*|@rpath/*)
          continue
          ;;
      esac
      local base
      base="$(basename "$dep")"
      if [[ -f "$dep" && ! -f "$FRAMEWORKS/$base" ]]; then
        copy_dylib "$dep"
        queue+=("$FRAMEWORKS/$base")
      fi
    done <<< "$deps"
  done
}

rewrite_all() {
  local all=("$BIN" "$FRAMEWORKS"/*.dylib)
  for target in "${all[@]}"; do
    local deps
    deps="$(otool -L "$target" | tail -n +2 | awk '{print $1}')"
    while IFS= read -r dep; do
      [[ -z "$dep" ]] && continue
      case "$dep" in
        /usr/lib/*|/System/*|@executable_path/*|@loader_path/*|@rpath/*)
          continue
          ;;
      esac
      local base
      base="$(basename "$dep")"
      if [[ -f "$FRAMEWORKS/$base" ]]; then
        install_name_tool -change "$dep" "@executable_path/../Frameworks/$base" "$target"
      fi
    done <<< "$deps"
  done
}

collect_deps
rewrite_all

echo "Signing bundle (ad-hoc)..."
for lib in "$FRAMEWORKS"/*.dylib; do
  codesign --force --sign - "$lib"
done
codesign --force --sign - "$APP"

echo "Built $APP"
