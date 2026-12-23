#!/usr/bin/env python3
"""Check the docs: links between them work, and every picture has a file for GitHub's light theme, one for its
dark theme and a description. Adapted from save-my-mornings' check."""

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
problems = []


def prose(path):
    """The text without code blocks, which hold examples rather than links."""
    return re.sub(r"```.*?```", "", path.read_text(encoding="utf-8"), flags=re.S)


def slug(heading):
    return re.sub(r"[^\w\- ]", "", re.sub(r"[`*]", "", heading).strip().lower()).replace(" ", "-")


files = sorted([*ROOT.glob("*.md"), *(ROOT / "docs").rglob("*.md"), *(ROOT / ".github").rglob("*.md"), *(ROOT / "examples").rglob("*.md")])
headings = {f: {slug(l.lstrip("#")) for l in prose(f).splitlines() if l.startswith("#")} for f in files}

for f in files:
    for link in re.findall(r"\]\(([^)\s]+)\)", prose(f)):
        if "://" in link or link.startswith("mailto:"):
            continue
        path, _, anchor = link.partition("#")
        target = (f.parent / path).resolve() if path else f
        if not target.exists() or (anchor and target.suffix == ".md" and anchor not in headings.get(target, ())):
            problems.append(f"{f.relative_to(ROOT)}: broken link {link}")

# GitHub shows the file for the reader's GitHub theme, so each picture needs both, drawn from one source
images = ROOT / "docs/images"
shown = set()
for f in files:
    for picture in re.findall(r"<picture>.*?</picture>", prose(f), flags=re.S):
        links = re.findall(r'srcset="([^"]+)"', picture) + re.findall(r'src="([^"]+)"', picture)
        for theme, link in zip(("dark", "light"), links):
            file = (f.parent / link).resolve()
            shown.add(file)
            if not file.exists() or not re.search(rf"-{theme}\.(svg|png)$", file.name):
                problems.append(f"{f.relative_to(ROOT)}: {link} isn't a picture for the {theme} theme")
        if len(links) != 2 or 'alt=""' in picture or "alt=" not in picture:
            problems.append(f"{f.relative_to(ROOT)}: a picture needs a dark file, a light one and a description")
if images.exists():
    problems += [f"docs/images/{i.name} isn't used anywhere" for i in sorted(images.glob("*.*")) if i.suffix in (".svg", ".png") and i.resolve() not in shown]

print("\n".join(problems) or f"docs ok: {len(files)} files")
sys.exit(bool(problems))
