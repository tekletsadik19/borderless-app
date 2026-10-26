#!/bin/zsh
# Build and launch Borderless on the "iPhone Duo" simulator, laid out at the
# Duo's screen size. Xcode ships no Duo device type, so this is an iPhone 17
# Pro Max simulator renamed, with the app sized by -DEBUG_DUO (see DuoFrame.swift).
# Usage: tools/run-duo.sh [inner|outer|innerLandscape|outerLandscape]
set -e
cd "${0:A:h}/.."
mode=${1:-inner}
id=$(xcrun simctl list devices available | awk -F'[()]' '/iPhone Duo/ {print $2; exit}')
[ -n "$id" ] || { echo "No 'iPhone Duo' simulator. Create: xcrun simctl create 'iPhone Duo' com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro-Max com.apple.CoreSimulator.SimRuntime.iOS-26-0"; exit 1; }
xcrun simctl bootstatus "$id" -b >/dev/null
open -a Simulator
xcodebuild -scheme Borderless -destination "platform=iOS Simulator,id=$id" -derivedDataPath build/duo build | tail -1
xcrun simctl install "$id" "$(find build/duo -name Borderless.app -path '*iphonesimulator*' | head -1)"
xcrun simctl terminate "$id" app.borderless.app 2>/dev/null || true
xcrun simctl launch "$id" app.borderless.app -DEBUG_SEED_SESSION -UITEST_FAKE_PERMISSIONS -DEBUG_DUO "$mode"
