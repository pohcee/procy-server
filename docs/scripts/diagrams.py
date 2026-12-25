#!/usr/bin/env python3
"""Writes the translated copies of the docs' diagrams (static/images/procy-<name>.<language>.svg).

The texts are in image-texts/<language>.json by their English text (all of them: image-texts/en.json). A text
without a translation, such as a command, stays as it is. Run it after changing a diagram or a translation.
"""
import json
import re
from pathlib import Path

DOCS = Path(__file__).resolve().parent.parent
NAMES = ["hero", "commands", "on-demand-tunnel", "pairing", "permissions", "principle", "quick-start"]

for file in sorted((DOCS / "image-texts").glob("*.json")):
    lang = file.stem
    if lang == "en":
        continue
    texts = json.loads(file.read_text())
    for name in NAMES:
        svg = (DOCS / f"static/images/procy-{name}.svg").read_text()
        out = re.sub(r"(<text[^>]*>)(.*?)(</text>)", lambda m: m[1] + (texts.get(m[2]) or m[2]) + m[3], svg, flags=re.S)
        (DOCS / f"static/images/procy-{name}.{lang}.svg").write_text(out)
