#!/usr/bin/env bash
# From the repository root: package-desktop.sh OS ARCH VERSION
# Keep the exact packaged binary for the release SBOM.
set -euo pipefail
os=$1
arch=$2
version=$3
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-dev\.[0-9]+)?$ ]] || exit 2
[[ $arch == amd64 || $arch == arm64 ]] || exit 2
name=cool-code-desktop
app="Cool-Code"
id=io.github.rushikeshg25.coolcode
if [[ $version == *-dev.* ]]; then
  name+=-dev
  app+=" Dev"
  id+=.dev
fi
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
binary="dist/${name}_${os}_${arch}"
ldflags="-s -w -X main.version=$version"
case $os in
  linux)
    [[ $(go env GOHOSTOS) == linux && $(go env GOHOSTARCH) == "$arch" ]]
    archive="dist/${name}_ubuntu_${arch}.deb"
    (cd desktop && CGO_ENABLED=1 go build -trimpath -ldflags="$ldflags" -o "../$binary" .)
    "$binary" --version | grep -Fx "Cool-Code Desktop $version"
    pkg="$work/package"
    install -Dm755 "$binary" "$pkg/usr/bin/$name"
    mkdir -p "$pkg/DEBIAN" "$pkg/usr/share/applications" "$work/debian"
    cat > "$pkg/usr/share/applications/$name.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=$app
Comment=Open a project in Cool-Code Desktop
Exec=$name
Icon=$name
Terminal=false
Categories=Development;
EOF
    install -Dm644 .github/scripts/icon.svg "$pkg/usr/share/icons/hicolor/scalable/apps/$name.svg"
    # Resolve the ABI requirements of this build on the target Ubuntu runner.
    touch "$work/debian/control"
    deps=$(cd "$work" && dpkg-shlibdeps -O "package/usr/bin/$name")
    [[ $deps == shlibs:Depends=* ]]
    cat > "$pkg/DEBIAN/control" <<EOF
Package: $name
Version: ${version/-dev./~dev.}
Architecture: $arch
Section: devel
Priority: optional
Maintainer: rushikeshg25 <45139653+rushikeshg25@users.noreply.github.com>
Depends: ${deps#shlibs:Depends=}, libgles2
Recommends: git
Homepage: https://github.com/rushikeshg25/cool-code
Description: Native desktop client for the Cool-Code coding agent
EOF
    dpkg-deb --root-owner-group --build "$pkg" "$archive"
    dpkg-deb --info "$archive"
    ;;
  darwin)
    archive="dist/${name}_macos_${arch}.zip"
    bundle="$work/$app.app"
    mkdir -p "$bundle/Contents/MacOS"
    exe="$bundle/Contents/MacOS/$name"
    (cd desktop && GOARCH=$arch CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0 go build -trimpath -ldflags="$ldflags" -o "$exe" .)
    cat > "$bundle/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>$id</string>
  <key>CFBundleName</key><string>$app</string>
  <key>NSMicrophoneUsageDescription</key><string>Dictate prompts on this device when you press the microphone button.</string>
  <key>CFBundleExecutable</key><string>$name</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version%%-*}</string>
  <key>CFBundleVersion</key><string>${version%%-*}</string>
  <key>NSHighResolutionCapable</key><true/>
</dict></plist>
EOF
    plutil -lint "$bundle/Contents/Info.plist"
    codesign --force --sign - "$bundle"
    codesign --verify --strict "$bundle"
    test "$(lipo -archs "$exe")" = "${arch/amd64/x86_64}"
    if [[ $(go env GOHOSTARCH) == "$arch" ]]; then
      "$exe" --version | grep -Fx "Cool-Code Desktop $version"
    fi
    cp "$exe" "$binary"
    ditto -c -k --keepParent "$bundle" "$archive"
    unzip -tq "$archive"
    ;;
  windows)
    [[ $arch == amd64 ]]
    binary+=.exe
    archive="dist/${name}_windows_${arch}.zip"
    (cd desktop && GOOS=windows GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags="$ldflags -H=windowsgui" -o "../$binary" .)
    file "$binary" | grep -F 'PE32+ executable (GUI) x86-64'
    cp "$binary" "$work/$name.exe"
    zip -qj "$work/app.zip" "$work/$name.exe"
    mv "$work/app.zip" "$archive"
    unzip -tq "$archive"
    ;;
  *) exit 2 ;;
esac
if [[ -n ${GITHUB_ENV:-} ]]; then
  printf 'BINARY=%s\nARCHIVE=%s\n' "$binary" "$archive" >> "$GITHUB_ENV"
fi
