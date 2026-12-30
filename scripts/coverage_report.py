#!/usr/bin/env python3
"""汇总各镜像的 TA 覆盖率；ID 只在各自的镜像内有效。"""
import re
import sys
from pathlib import Path


def collect(root, raw, selected=None):
    root = root.resolve()
    rows = {}
    maps = sorted(p for p in (raw / "maps").glob("*/map.covmap")
                  if selected is None or p.parent.name in selected)
    if not maps:
        raise ValueError("no coverage maps")
    for path in maps:
        dump_dir = raw / "dumps" / path.parent.name
        dumps = sorted(dump_dir.glob("*"))
        if not dumps:
            raise ValueError(f"no coverage dump for {path}")
        ids = {}
        for line in path.read_text().splitlines():
            ident, location, name = line.split(maxsplit=2)
            filename, _, line_no = location.rpartition(":")
            ident = int(ident)
            if ident in ids or not line_no.isdigit():
                raise ValueError(f"invalid map row in {path}: {line}")
            ids[ident] = (filename, int(line_no), name)
        counts = dict.fromkeys(ids, 0)
        for dump in dumps:
            if not dump.is_file():
                raise ValueError(f"invalid dump: {dump}")
            for line in dump.read_text().splitlines():
                ident, count = map(int, line.split())
                if ident not in counts or count < 0:
                    raise ValueError(f"invalid dump row in {dump}: {line}")
                counts[ident] += count
        for ident, (filename, line_no, name) in ids.items():
            if not filename:
                continue
            resolved = Path(filename).resolve()
            try:
                rel = resolved.relative_to(root).as_posix()
            except ValueError:
                continue
            if not rel.startswith(("modules/", "src/")):
                continue
            name = re.sub(r"~[0-9]+(?=\.)", "", name)
            if rel == "src/main.ta":
                name = re.sub(r"^main(?:~[0-9]+)?[.$]", "", name)
            key = (rel, line_no, name)
            rows[key] = rows.get(key, 0) + counts[ident]
    files = {p.relative_to(root).as_posix() for directory in ("modules", "src")
             for p in (root / directory).rglob("*.ta")}
    seen = {key[0] for key in rows}
    return {"rows": rows, "unseen": sorted(files - seen), "images": len(maps)}


def main():
    if len(sys.argv) < 4:
        raise SystemExit("usage: coverage_report.py <project-root> <raw-dir> <report> [image ...]")
    root, raw, output = map(Path, sys.argv[1:4])
    result = collect(root, raw, set(sys.argv[4:]) if sys.argv[4:] else None)
    rows = result["rows"]
    lines = [f"Images: {result['images']}"]
    for label, select in (("function", lambda line: line == 0), ("statement", lambda line: line > 0)):
        counts = [count for (_, line, _), count in rows.items() if select(line)]
        hit = sum(count > 0 for count in counts)
        pct = 100 * hit / len(counts) if counts else 0
        lines.append(f"TA {label} coverage: {hit}/{len(counts)} ({pct:.2f}%)")
    lines.extend(["", "Source files not represented in any instrumented image:"])
    lines.extend(result["unseen"] or ["(none)"])
    lines.append("\nLocations:")
    for (file, line, name), count in sorted(rows.items()):
        lines.append(f"{'HIT ' if count else 'MISS'} {count:>8} {file}:{line} {name}")
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text("\n".join(lines) + "\n")
    print("\n".join(lines[:3]))
    print(f"Unrepresented source files: {len(result['unseen'])}")
    print(f"Report: {output}")


if __name__ == "__main__":
    main()
