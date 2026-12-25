"""Forward (non-history) redaction of local machine paths in tracked text files.

Replaces a Windows/MSYS/macOS/Linux home-directory prefix such as
C:\\Users\\<name>, C:/Users/<name>, /c/Users/<name>, /Users/<name> or
/home/<name> with the literal <home>. Nothing else in a file changes, so
evidence keeps its meaning and JSON stays valid (the replacement contains no
quote or backslash). Placeholder users listed in KEEP are left alone.

usage: python -I redact_local_paths.py <tree root> [--apply]
Without --apply it only reports what it would change (dry run).
"""
import json, pathlib, re, sys

KEEP = {"ops", "<user>", "nonroot", "runner"}   # documented placeholder / CI users
RX = re.compile(r"(?i)(?:[A-Z]:(?:\\\\|\\|/){1,2}Users(?:\\\\|\\|/){1,2}|/c/Users/|/Users/|/home/)([A-Za-z0-9._-]+)")
TEXT = {".md", ".txt", ".log", ".json", ".js", ".mjs", ".sh", ".py", ".yaml", ".yml", ".go", ".err", ".prom", ".html", ".csv", ".sql"}

def redact(s):
    n = 0
    def sub(m):
        nonlocal n
        if m.group(1).lower() in KEEP:
            return m.group(0)
        n += 1
        return "<home>"
    return RX.sub(sub, s), n

def main():
    root, apply = pathlib.Path(sys.argv[1]), "--apply" in sys.argv[2:]
    total = files = 0
    for p in sorted(root.rglob("*")):
        if not p.is_file() or p.suffix.lower() not in TEXT or ".git" in p.parts or "node_modules" in p.parts:
            continue
        try:
            s = p.read_bytes().decode("utf-8")   # byte-exact: keeps CRLF/LF as they are
        except UnicodeDecodeError:
            continue
        out, n = redact(s)
        if not n:
            continue
        if p.suffix == ".json":
            json.loads(out)          # must still parse; raises otherwise
        files += 1; total += n
        print(f"{n:5d} {p.relative_to(root).as_posix()}")
        if apply:
            p.write_bytes(out.encode("utf-8"))
    print(f"{'redacted' if apply else 'would redact'}: {total} occurrences in {files} files")

if __name__ == "__main__":
    main()
