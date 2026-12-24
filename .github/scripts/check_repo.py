"""Checks on the repository itself: links, JSON, line endings and files that must not be committed.

    python .github/scripts/check_repo.py
"""
import json
import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import unquote

ROOT = Path(__file__).resolve().parents[2]
FORBIDDEN = re.compile(r"^(thinking|wears|plans)/|^(AGENTS|CLAUDE)\.md$|(^|/)\.env|\.(exe|dll|so|dylib|elf|vsix|pem|key)$")
problems = []


def git(*args):
    return subprocess.run(["git", *args], cwd=ROOT, capture_output=True, text=True, encoding="utf-8", check=True).stdout


def anchors(text):
    """GitHub's heading anchors."""
    found = set()
    for heading in re.findall(r"^#{1,6} (.+)$", re.sub(r"```.*?```", "", text, flags=re.S), flags=re.M):
        slug = re.sub(r"[^\w\- ]", "", re.sub(r"\[([^]]*)\]\([^)]*\)", r"\1", heading).lower()).strip().replace(" ", "-")
        n, base = 1, slug
        while slug in found:
            slug, n = f"{base}-{n}", n + 1
        found.add(slug)
    return found


def check_links(path):
    text = path.read_text(encoding="utf-8")
    prose = re.sub(r"```.*?```|`[^`\n]*`", "", text, flags=re.S)
    links = re.findall(r"\]\(([^)\s]+)", prose) + re.findall(r'(?:href|src)="([^"]+)"', prose)
    for link in links:
        if re.match(r"[a-z]+:", link):
            continue
        file, _, anchor = unquote(link).partition("#")
        target = (path.parent / file).resolve() if file else path
        if not target.exists():
            problems.append(f"{path.relative_to(ROOT)}: broken link {link}")
        elif anchor and target.suffix == ".md" and anchor not in anchors(target.read_text(encoding="utf-8")):
            problems.append(f"{path.relative_to(ROOT)}: no heading for {link}")


def main():
    tracked = git("ls-files").splitlines()
    problems.extend(f"{f}: must not be committed" for f in tracked if FORBIDDEN.search(f))
    # Include new files, so the script is useful before committing.
    files = sorted(set(tracked) | set(git("ls-files", "--others", "--exclude-standard").splitlines()))
    links = 0
    for name in files:
        path = ROOT / name
        if not path.is_file():
            continue
        if path.suffix == ".md":
            check_links(path)
            links += 1
        if path.suffix == ".json":
            try:
                json.loads(path.read_text(encoding="utf-8"))
            except ValueError as e:
                problems.append(f"{name}: {e}")
    for line in git("ls-files", "--eol").splitlines():
        info, name = line.split("\t", 1)
        if info.split()[0] in ("i/crlf", "i/mixed"):
            problems.append(f"{name}: committed with Windows line endings")
    print("\n".join(problems) or f"{len(files)} files checked, {links} of them Markdown: no problems")
    sys.exit(bool(problems))


if __name__ == "__main__":
    main()
