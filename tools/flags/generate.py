#!/usr/bin/env python3
"""Vendor round flags (HatScripts/circle-flags, MIT) and render Android drawables.

  python3 tools/flags/generate.py --fetch   # download the SVGs listed below into design/flags
  python3 tools/flags/generate.py           # render design/flags/*.svg -> android flag_<cc>.png (192px)

Region codes are the ones the apps use: onboarding countries, wallet currencies, Ethiopia.
EU is the euro; US the dollar.
"""
import pathlib, subprocess, sys, urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
SVG = ROOT / "design/flags"
OUT = ROOT / "android/app/src/main/res/drawable-nodpi"
REGIONS = "nl de fr be it es se no dk fi gb ie ch at et eu us".split()
SOURCE = {"eu": "european_union"}  # circle-flags names the EU file differently
BASE = "https://raw.githubusercontent.com/HatScripts/circle-flags/gh-pages/flags/{}.svg"


def fetch():
    SVG.mkdir(parents=True, exist_ok=True)
    for cc in REGIONS:
        (SVG / f"{cc}.svg").write_bytes(urllib.request.urlopen(BASE.format(SOURCE.get(cc, cc)), timeout=30).read())
        print("fetched", cc)


def render():
    for cc in REGIONS:
        subprocess.run(["rsvg-convert", "-w", "192", "-h", "192", "-o", str(OUT / f"flag_{cc}.png"), str(SVG / f"{cc}.svg")], check=True)
    print("rendered", len(REGIONS))


if __name__ == "__main__":
    fetch() if "--fetch" in sys.argv else render()
