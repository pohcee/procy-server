#!/usr/bin/env python3
"""Checks and completes the translated docs (content.<language>/) against the English pages (content/).

  scripts/translations.py finish <language> [page...]   add the heading ids and the English page's hash, then check
  scripts/translations.py check [language...]           check only: the structure must match the English page's

A translation keeps the English page's headings (levels and order), code blocks, shortcodes and link targets.
Its headings get the English ids ({#...}), so every link to a section works in every language. `source_hash` is the
English page it was made from: when that page changes, the site shows a note on the translation.
"""
import hashlib
import re
import sys
from pathlib import Path

DOCS = Path(__file__).resolve().parent.parent
LANGUAGES = ["de", "fr", "es", "pt-br", "ja", "it"]
FENCE = re.compile(r"^\s*(```+|~~~+)")
HEADING = re.compile(r"^(#{1,6})\s+(.*?)\s*$")
HEADING_ID = re.compile(r"\s*\{#([^}]+)\}\s*$")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def split(text):
    m = re.match(r"---\n(.*?)\n---\n", text, re.S)
    if not m:
        raise ValueError("no front matter")
    return m[1], text[m.end():]


def parse(body):
    """The headings [(line, level, text)], code blocks and the text outside code blocks."""
    headings, blocks, prose, fence, block = [], [], [], None, []
    for n, line in enumerate(body.split("\n")):
        m = FENCE.match(line)
        if fence:
            block.append(line.strip())
            if m and m[1][0] == fence[0] and len(m[1]) >= len(fence):
                blocks.append("\n".join(block))
                fence = None
        elif m:
            fence, block = m[1], [line.strip()]
        else:
            prose.append(line)
            h = HEADING.match(line)
            if h:
                headings.append((n, len(h[1]), h[2]))
    return headings, blocks, "\n".join(prose)


def ids(headings):
    """The ids Hugo gives the English headings (goldmark, autoHeadingIDType github)."""
    seen, out = set(), []
    for _, _, text in headings:
        own = HEADING_ID.search(text)
        if own:
            i = own[1]
        else:
            i = re.sub(r"[^\w\- ]", "", text.strip().lower()).replace(" ", "-") or "heading"
            base, n = i, 0
            while i in seen:
                n += 1
                i = f"{base}-{n}"
        seen.add(i)
        out.append(i)
    return out


def uncomment(block):
    """A code block without its comments, which may be translated, and without mermaid labels."""
    if re.match(r"[`~]+\s*mermaid", block):
        return "mermaid"
    lines = [re.sub(r"(^|\s+)(#|//|--\s|;).*$", "", l).rstrip() for l in block.split("\n")]
    return "\n".join(l for l in lines if l)


def targets(prose):
    return sorted(re.findall(r"\]\(\s*([^)\s]+)", prose) + re.findall(r"^\[[^\]]+\]:\s*(\S+)", prose, re.M))


def shortcodes(prose):
    out = []
    for name, args in re.findall(r"\{\{[<%]\s*(/?[\w-]+)\s*(.*?)\s*[>%]\}\}", prose, re.S):
        if name in ("tab", "expand"):
            args = ""  # shown to the reader
        args = re.sub(r'title="[^"]*"', "", args).strip()
        out.append(f"{name} {args}".strip())
    return out


def keys(front):
    return [m for m in re.findall(r"^([\w-]+):", front, re.M)]


def check(lang, rel):
    src, dst = DOCS / "content" / rel, DOCS / f"content.{lang}" / rel
    problems = []
    efront, ebody = split(src.read_text())
    try:
        tfront, tbody = split(dst.read_text())
    except ValueError as e:
        return [str(e)]
    m = re.search(r"^source_hash: (\w+)$", tfront, re.M)
    if not m:
        return ["no source_hash: run `scripts/translations.py finish`"]
    if m[1] != digest(src):
        return []  # the English page changed since: the site says so on the page
    want = [k for k in keys(efront) if k != "aliases"]
    if [k for k in keys(tfront) if k != "source_hash"] != want:
        problems.append(f"front matter keys differ: want {want}")
    for k in ("weight", "slug"):
        a, b = (re.search(rf"^{k}: *(.*)$", f, re.M) for f in (efront, tfront))
        if a and (not b or a[1] != b[1]):
            problems.append(f"front matter {k} differs")
    eh, eb, ep = parse(ebody)
    th, tb, tp = parse(tbody)
    if [h[1] for h in eh] != [h[1] for h in th]:
        problems.append(f"headings differ: {len(eh)} in English, {len(th)} here (or other levels)")
    elif ids(eh) != ids(th):
        problems.append("heading ids differ: run `scripts/translations.py finish`")
    if len(eb) != len(tb):
        problems.append(f"code blocks differ: {len(eb)} in English, {len(tb)} here")
    else:
        for i, (a, b) in enumerate(zip(eb, tb), 1):
            if uncomment(a) != uncomment(b):
                problems.append(f"code block {i} differs beyond its comments")
    a, b = targets(ep), targets(tp)
    if a != b:
        problems.append(f"links differ: missing {sorted(set(a) - set(b))}, extra {sorted(set(b) - set(a))}"
                        f"{'' if set(a) != set(b) else ' (count)'}")
    if shortcodes(ep) != shortcodes(tp):
        problems.append("shortcodes differ")
    rows = [len(re.findall(r"^\s*\|", p, re.M)) for p in (ep, tp)]
    if rows[0] != rows[1]:
        problems.append(f"table rows differ: {rows[0]} in English, {rows[1]} here")
    return problems


def finish(lang, rel):
    src, dst = DOCS / "content" / rel, DOCS / f"content.{lang}" / rel
    front, body = split(dst.read_text())
    front = re.sub(r"^aliases:.*\n(?:\s*- .*\n?)*", "", front + "\n", flags=re.M)
    front = re.sub(r"^source_hash:.*\n", "", front, flags=re.M).rstrip("\n")
    eh = parse(split(src.read_text())[1])[0]
    th = parse(body)[0]
    if [h[1] for h in eh] == [h[1] for h in th]:
        lines = body.split("\n")
        for (n, level, text), i in zip(th, ids(eh)):
            lines[n] = f"{'#' * level} {HEADING_ID.sub('', text)} {{#{i}}}"
        body = "\n".join(lines)
    dst.write_text(f"---\n{front}\nsource_hash: {digest(src)}\n---\n{body}")


def main():
    if len(sys.argv) < 2 or sys.argv[1] not in ("check", "finish"):
        sys.exit(__doc__)
    langs = sys.argv[2:3] if sys.argv[1] == "finish" else sys.argv[2:] or LANGUAGES
    pages = sorted(str(p.relative_to(DOCS / "content")) for p in (DOCS / "content").rglob("*.md"))
    bad = 0
    for lang in langs:
        only = sys.argv[3:] if sys.argv[1] == "finish" else []
        done = [p for p in pages if (DOCS / f"content.{lang}" / p).exists() and (not only or p in only)]
        for p in (DOCS / f"content.{lang}").rglob("*.md"):
            if str(p.relative_to(DOCS / f"content.{lang}")) not in pages:
                bad += 1
                print(f"content.{lang}: {p.name} has no English page")
        for rel in done:
            if sys.argv[1] == "finish":
                finish(lang, rel)
            for problem in check(lang, rel):
                bad += 1
                print(f"content.{lang}/{rel}: {problem}")
        if not only:
            missing = [p for p in pages if p not in done]
            old = [r for r in done if digest(DOCS / "content" / r) not in (DOCS / f"content.{lang}" / r).read_text()]
            print(f"{lang}: {len(done)} of {len(pages)} pages, {len(old)} older than the English page"
                  + (f"; missing: {', '.join(missing)}" if missing else ""))
    sys.exit(1 if bad else 0)


if __name__ == "__main__":
    main()
