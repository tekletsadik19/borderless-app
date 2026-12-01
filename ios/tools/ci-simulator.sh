#!/usr/bin/env bash
# Prints the UDID of the simulator snapshot tests run on: an iPhone 16 on
# the newest installed iOS ${IOS_MAJOR:-18}.x runtime, created if missing.
#
# Snapshot references are pixel comparisons, so they only hold for the
# OS they were recorded on. Asking xcodebuild for "name=iPhone 16" lets
# the runner image pick whatever OS it has newest (it picked iOS 26.2 in
# Nov 2026 and every snapshot failed). This pins the major version and
# fails loudly when the runner has none, instead of silently drifting.
#
# Used by .github/workflows/ios-ci.yml and ios-snapshots-record.yml.
set -euo pipefail

major="${IOS_MAJOR:-18}"
device_type="com.apple.CoreSimulator.SimDeviceType.iPhone-16"

runtime=$(xcrun simctl list runtimes -j | python3 -c '
import json, sys
major = sys.argv[1]
rts = [r for r in json.load(sys.stdin)["runtimes"]
       if r.get("isAvailable") and r.get("platform") == "iOS" and r["version"].split(".")[0] == major]
rts.sort(key=lambda r: [int(p) for p in r["version"].split(".")])
print(rts[-1]["identifier"] + " " + rts[-1]["version"] if rts else "")
' "$major")

if [ -z "$runtime" ]; then
  echo "no iOS ${major}.x simulator runtime installed; installed runtimes:" >&2
  xcrun simctl list runtimes >&2
  exit 1
fi
read -r runtime_id runtime_version <<<"$runtime"
name="Snapshots iPhone 16 (iOS ${runtime_version})"

udid=$(xcrun simctl list devices -j | python3 -c '
import json, sys
name, runtime = sys.argv[1], sys.argv[2]
for d in json.load(sys.stdin)["devices"].get(runtime, []):
    if d["name"] == name and d.get("isAvailable"):
        print(d["udid"]); break
' "$name" "$runtime_id")

if [ -z "$udid" ]; then
  udid=$(xcrun simctl create "$name" "$device_type" "$runtime_id")
fi

echo "snapshot simulator: $name ($udid)" >&2
echo "$udid"
