#!/usr/bin/env bash
# build-macos.sh 在 macOS 上构建通用二进制（arm64 + amd64）、.app、zip、dmg。
#
# 产物（dist/）：
#   WorkBuddyOne.app                     直接双击运行（已 ad-hoc 签名）
#   WorkBuddyOne-v<ver>-macos.zip        自动更新用的资产：只含裸二进制 WorkBuddyOne
#   WorkBuddyOne-v<ver>-macos-app.zip    拖进「应用程序」的 .app 压缩包
#   WorkBuddyOne-v<ver>-macos.dmg        装 dmg（带 Applications 快捷方式）
#
# 用法：scripts/build-macos.sh
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
DIST="$ROOT/dist"
BUILD="$ROOT/build"

VER=$(grep -E 'appVersion = "' cmd/wbone/main.go | head -1 | sed -E 's/.*appVersion = "([^"]+)".*/\1/')
if [ -z "$VER" ]; then
  echo "无法从 cmd/wbone/main.go 读取 appVersion" >&2
  exit 1
fi
echo "==> WorkBuddyOne macOS v$VER"

rm -rf "$BUILD" "$DIST"
mkdir -p "$BUILD" "$DIST"

# 唯一需要 cgo 的地方是 AppKit 胶水（Dock 图标/菜单栏/重新打开事件，见 cmd/wbone/cocoa_darwin.m）；
# 数据访问仍是系统 sqlite3 CLI，不依赖第三方库。交叉编译靠 clang -arch。
for arch in arm64 amd64; do
  echo "==> build $arch"
  case "$arch" in
    arm64) ccarch=arm64 ;;
    amd64) ccarch=x86_64 ;;
  esac
  CGO_ENABLED=1 GOOS=darwin GOARCH=$arch CC="clang -arch $ccarch" \
    go build -trimpath -ldflags "-s -w" -o "$BUILD/WorkBuddyOne-$arch" ./cmd/wbone
done

echo "==> lipo universal"
lipo -create -output "$BUILD/WorkBuddyOne" "$BUILD/WorkBuddyOne-arm64" "$BUILD/WorkBuddyOne-amd64"
lipo -archs "$BUILD/WorkBuddyOne"
if ! grep -aq "$VER" "$BUILD/WorkBuddyOne"; then
  echo "二进制里缺少版本串 $VER" >&2
  exit 1
fi

# 自动更新资产：裸二进制，解包后校验 Mach-O 头并替换自身。
( cd "$BUILD" && zip -q "$DIST/WorkBuddyOne-v$VER-macos.zip" WorkBuddyOne )

echo "==> assemble WorkBuddyOne.app"
APP="$DIST/WorkBuddyOne.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BUILD/WorkBuddyOne" "$APP/Contents/MacOS/WorkBuddyOne"
cp "$ROOT/packaging/macos/AppIcon.icns" "$APP/Contents/Resources/AppIcon.icns"
sed "s/__VERSION__/$VER/g" "$ROOT/packaging/macos/Info.plist" > "$APP/Contents/Info.plist"
chmod +x "$APP/Contents/MacOS/WorkBuddyOne"
printf 'APPL????' > "$APP/Contents/PkgInfo"

# ad-hoc 签名：Apple Silicon 上未签名的 arm64 二进制会被系统直接杀掉。
codesign --force --deep --sign - "$APP" >/dev/null
codesign --verify --deep --strict "$APP" && echo "codesign OK (ad-hoc)"

( cd "$DIST" && zip -qry "WorkBuddyOne-v$VER-macos-app.zip" WorkBuddyOne.app )

# 可选 dmg：有 hdiutil 就做，失败不阻塞（zip 已经能用）。
if command -v hdiutil >/dev/null 2>&1; then
  STAGE="$BUILD/dmg"
  mkdir -p "$STAGE"
  cp -R "$APP" "$STAGE/"
  ln -s /Applications "$STAGE/Applications"
  if hdiutil create -volname "WorkBuddy 管家" -srcfolder "$STAGE" -ov -format UDZO \
      "$DIST/WorkBuddyOne-v$VER-macos.dmg" >/dev/null 2>&1; then
    echo "dmg OK"
  else
    echo "dmg 生成失败（不影响 zip/App）" >&2
  fi
fi

# 可选 pkg：标准 macOS 安装器（双击 → 下一步 → 装进 /Applications）。
if command -v pkgbuild >/dev/null 2>&1; then
  if pkgbuild --component "$APP" --install-location /Applications \
      --identifier local.workbuddyone.macos.pkg --version "$VER" \
      --ownership recommended "$DIST/WorkBuddyOne-v$VER-macos.pkg" >/dev/null; then
    echo "pkg OK"
  else
    echo "pkg 生成失败（不影响 zip/dmg/App）" >&2
  fi
fi

echo "==> checksums"
( cd "$DIST" && shasum -a 256 *.zip *.dmg *.pkg 2>/dev/null > checksums.txt || true; cat checksums.txt )

echo "==> done"
ls -lh "$DIST"
