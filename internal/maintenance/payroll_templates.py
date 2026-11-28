"""Render and verify every field impression on installed payroll slip PDFs."""
import io
import json
import sys
from pathlib import Path

import pymupdf

root = Path(sys.argv[1])
custom_root = Path(sys.argv[2])
field_maps = json.load(sys.stdin)
marker = "98765.43"
failed = False
for year in sys.argv[3:]:
    for slip_type in ("t4", "t4a", "rl1"):
        relative = Path(year) / f"{slip_type}.pdf"
        candidates = (custom_root / relative, root / relative)
        path = next((candidate for candidate in candidates if candidate.is_file()), None)
        layout = field_maps.get(year, {}).get(slip_type)
        label = f"{slip_type.upper()} {year}"
        if path is None and layout is None:
            print(f"{label} — no template installed (facsimile fallback)")
            continue
        try:
            if path is None or layout is None:
                raise ValueError("template PDF and field map must both be installed")
            with pymupdf.open(path) as doc:
                if doc.is_encrypted or len(doc) == 0:
                    raise ValueError("expected an unencrypted PDF with an employee-copy page")
                page = doc[0]
                if list(page.widgets()):
                    raise ValueError("template must be flattened")
                rectangles = []
                for offset in layout["offsets"]:
                    for key, field in layout["fields"].items():
                        x, y = field["x"], field["y"] + offset
                        rect = pymupdf.Rect(x, y, x + field["w"], y + field["h"])
                        if rect not in page.rect:
                            raise ValueError(f"{key} falls outside the page")
                        align = {"L": 0, "C": 1, "R": 2}[field["align"]]
                        if page.insert_textbox(rect, marker, fontsize=6, align=align) < 0:
                            raise ValueError(f"{key} cannot contain its marker")
                        rectangles.append((key, rect))
                rendered = doc.tobytes()
            with pymupdf.open(stream=io.BytesIO(rendered), filetype="pdf") as check:
                for key, rect in rectangles:
                    if marker not in check[0].get_text(clip=rect):
                        raise ValueError(f"{key} is missing its marker")
                check[0].get_pixmap()
            print(f"{label} — {len(rectangles)} field impressions verified")
        except (RuntimeError, ValueError) as exc:
            failed = True
            print(f"{label} — {exc}", file=sys.stderr)
sys.exit(int(failed))
