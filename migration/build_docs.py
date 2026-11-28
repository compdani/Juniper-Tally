#!/usr/bin/env python3
"""Build web/src/docs/content.ts from the Laravel documentation Blade pages.

The Laravel docs are Livewire components: a small PHP header followed by a
Blade body. This script extracts the body's ordered blocks (headings, text,
lists, Flux tables, plain tables, screenshots and callouts) so the Vue docs
render tables and figures instead of flattening everything into paragraphs.

Run from the repository root:
    python3 migration/build_docs.py
"""

from __future__ import annotations

import html
import json
import re
import sys
from pathlib import Path

# Resolve against the repository root rather than the caller's working
# directory. Running this from another directory used to find no pages and
# overwrite content.ts with an empty list.
ROOT = Path(__file__).resolve().parent.parent
SOURCE = ROOT / "resources/views/pages/docs"
TARGET = ROOT / "web/src/docs/content.ts"


def unescape_php(text: str) -> str:
    return (
        text.replace("\\'", "'")
        .replace('\\"', '"')
        .replace("\\\\", "\\")
        .replace("\\n", "\n")
        .replace("\\t", "\t")
    )


TRANS_RE = re.compile(
    r"\{\{\s*__\(\s*(['\"])((?:\\.|(?!\1).)*)\1.*?\}\}", re.S
)
BARE_TRANS_RE = re.compile(r"__\(\s*(['\"])((?:\\.|(?!\1).)*)\1[^)]*\)", re.S)


def translate(text: str) -> str:
    def replace(match: re.Match[str]) -> str:
        return unescape_php(match.group(2))

    text = TRANS_RE.sub(replace, text)
    text = BARE_TRANS_RE.sub(replace, text)
    # Blade comments and unresolved expressions.
    text = re.sub(r"\{\{--.*?--\}\}", " ", text, flags=re.S)
    text = re.sub(r"\{\{.*?\}\}", " ", text, flags=re.S)
    text = re.sub(r"\{!!.*?!!\}", " ", text, flags=re.S)
    # Blade control directives (their branch content stays in the body).
    text = re.sub(r"@(if|elseif|else|endif|foreach|endforeach|php|endphp|empty|endempty|unless|endunless|auth|endauth|guest|endguest)\b[^\n]*", " ", text)
    # Tags become spaces so adjacent words do not join.
    text = re.sub(r"<br\s*/?>", " ", text, flags=re.I)
    text = re.sub(r"</(p|div|li|h[1-6]|tr|td|th|table|ul|ol)>", " ", text, flags=re.I)
    text = re.sub(r"<[^>]+>", " ", text)
    text = html.unescape(text)
    text = re.sub(r"[ \t\r\f\v]+", " ", text)
    text = re.sub(r"\n\s*\n+", "\n", text)
    return text.strip()


def attribute(attrs: str, name: str) -> str:
    match = re.search(rf"(?::)?{re.escape(name)}=\"([^\"]*)\"", attrs, re.S)
    return translate(match.group(1)) if match else ""


def extract_title(raw: str) -> str:
    match = re.search(r"#\[Title\('Documentation\s*—\s*(.*?)'\)\]", raw)
    if match:
        return unescape_php(match.group(1))
    match = re.search(r"#\[Title\('(.*?)'\)\]", raw)
    return unescape_php(match.group(1)) if match else ""


def figure_block(attrs: str) -> dict[str, str]:
    src = attribute(attrs, "src")
    asset = re.search(r"asset\(\s*'([^']+)'\s*\)", attrs)
    if asset:
        src = "/" + asset.group(1).lstrip("/")
    return {
        "type": "figure",
        "src": src,
        "alt": attribute(attrs, "alt"),
        "caption": attribute(attrs, "caption"),
    }


BLOCK_RE = re.compile(
    r"<x-docs\.figure\b[^>]*/>"
    r"|<x-docs\.callout\b(?P<callout_attrs>[^>]*)>(?P<callout_body>.*?)</x-docs\.callout>"
    r"|<flux:heading\b[^>]*>(?P<heading>.*?)</flux:heading>"
    r"|<flux:subheading\b[^>]*>(?P<subheading>.*?)</flux:subheading>"
    r"|<flux:text\b[^>]*>(?P<text>.*?)</flux:text>"
    r"|<flux:table\b[^>]*>(?P<flux_table>.*?)</flux:table>"
    r"|<table\b[^>]*>(?P<table>.*?)</table>"
    r"|<(?P<list_tag>ul|ol)\b[^>]*>(?P<list>.*?)</(?P=list_tag)>"
    r"|<pre\b[^>]*>(?P<pre>.*?)</pre>"
    r"|<p\b[^>]*>(?P<para>.*?)</p>",
    re.S,
)


def extract_list(body: str) -> list[str]:
    items = re.findall(r"<li\b[^>]*>(.*?)</li>", body, re.S)
    return [translate(item) for item in items if translate(item)]


def extract_flux_table(body: str) -> dict[str, object]:
    columns = [
        translate(item)
        for item in re.findall(r"<flux:table\.column\b[^>]*>(.*?)</flux:table\.column>", body, re.S)
    ]
    rows: list[list[str]] = []
    for row in re.findall(r"<flux:table\.row\b[^>]*>(.*?)</flux:table\.row>", body, re.S):
        cells = re.findall(r"<flux:table\.cell\b[^>]*>(.*?)</flux:table\.cell>", row, re.S)
        if cells:
            rows.append([translate(cell) for cell in cells])
    return {"type": "table", "columns": columns, "rows": rows}


def extract_plain_table(body: str) -> dict[str, object]:
    columns = [translate(cell) for cell in re.findall(r"<th\b[^>]*>(.*?)</th>", body, re.S)]
    rows: list[list[str]] = []
    for row in re.findall(r"<tr\b[^>]*>(.*?)</tr>", body, re.S):
        cells = re.findall(r"<td\b[^>]*>(.*?)</td>", row, re.S)
        if cells:
            rows.append([translate(cell) for cell in cells])
    return {"type": "table", "columns": columns, "rows": rows}


def extract_blocks(raw: str) -> list[dict[str, object]]:
    body = raw.split("?>", 1)[1] if "?>" in raw else raw
    body = re.sub(r"\{\{--.*?--\}\}", " ", body, flags=re.S)
    blocks: list[dict[str, object]] = []
    consumed_until = -1
    matches = list(BLOCK_RE.finditer(body))
    for match in matches:
        if match.start() < consumed_until:
            continue
        if match.group(0).startswith("<x-docs.figure"):
            consumed_until = match.end()
            blocks.append(figure_block(match.group(0)))
            continue
        if match.group("callout_body") is not None:
            consumed_until = match.end()
            attrs = match.group("callout_attrs") or ""
            kind = attribute(attrs, "type") or "note"
            heading = attribute(attrs, "heading")
            text = translate(match.group("callout_body"))
            blocks.append(
                {
                    "type": "callout",
                    "kind": kind,
                    "heading": heading or {"tip": "Tip", "warning": "Heads up"}.get(kind, "Note"),
                    "text": text,
                }
            )
            continue
        if match.group("heading") is not None:
            consumed_until = match.end()
            blocks.append({"type": "heading", "text": translate(match.group("heading"))})
            continue
        if match.group("subheading") is not None:
            consumed_until = match.end()
            blocks.append({"type": "subheading", "text": translate(match.group("subheading"))})
            continue
        if match.group("text") is not None:
            consumed_until = match.end()
            text = translate(match.group("text"))
            if text:
                blocks.append({"type": "paragraph", "text": text})
            continue
        if match.group("flux_table") is not None:
            consumed_until = match.end()
            blocks.append(extract_flux_table(match.group("flux_table")))
            continue
        if match.group("table") is not None:
            consumed_until = match.end()
            blocks.append(extract_plain_table(match.group("table")))
            continue
        if match.group("list") is not None:
            consumed_until = match.end()
            items = extract_list(match.group("list"))
            if items:
                blocks.append(
                    {
                        "type": "list",
                        "ordered": match.group("list_tag") == "ol",
                        "items": items,
                    }
                )
            continue
        if match.group("pre") is not None:
            consumed_until = match.end()
            text = translate(match.group("pre"))
            if text:
                blocks.append({"type": "code", "text": text})
            continue
        if match.group("para") is not None:
            consumed_until = match.end()
            text = translate(match.group("para"))
            if text:
                blocks.append({"type": "paragraph", "text": text})
    return blocks


RETIRED_PAGES = {"languages", "united-kingdom"}
OUT_OF_SCOPE_COPY = re.compile(
    r"\b(?:CPP2?|QPP2?|QPIP|TD1|T4A?|RL-?1|ROE|PD7A|GIFI|CRA|SINs?|T3010|T2125|T5013|CCA|"
    r"Revenu Qu[eé]bec|Qu[eé]bec|UK|United Kingdom|French|Français|Canada Revenue Agency)\b"
    r"|capital cost allowance|document language|interface language|APP_LOCALE|official donation receipts?",
    re.I,
)

# These Laravel pages describe workflows that changed materially in PocketBase.
US_GUIDES = {
    "payroll": [
        ("Set up an employee", "Open Payroll → Employee setup to enter the employee’s pay frequency, rate, vacation policy and recurring items. An employee tax ID is encrypted when saved."),
        ("Calculate and post", "Create a pay run, select employees, enter their hours or regular pay, and review the draft. Net pay is gross pay less explicit deductions. Automatic US withholding is planned after parity."),
        ("Pay and reverse", "Post the pay run to record wages, contributions, deductions and net pay clearing. Payroll checks pay down clearing. Void issued checks before voiding the run."),
    ],
    "tax-returns": [
        ("Prepare a return", "Open Sales tax returns, set up a sales tax agency and its payable account, and define the rates you need. Select an agency and period to review the prepared amounts."),
        ("File or void", "Review the return before marking it filed. Filing locks the agency’s period against changes. Void a filing to reverse it and reopen the period."),
    ],
    "creating-a-company": [
        ("Set up a US company", "Enter the company name, state or region, fiscal year start and time zone. Use USD for home currency and enable foreign currencies as needed."),
        ("Prepare your books", "Set up your chart of accounts and opening balances, or import QuickBooks history. Set up sales tax agencies, rates and payment methods for your business."),
    ],
    "employee-portal": [
        ("Sign in", "Open the employee portal for your company and complete the email sign-in flow. Each employee sees their own posted pay statements."),
        ("View pay statements", "The pay history lists the pay date, period, hours, gross wages, deductions and net pay."),
    ],
}

US_RETIRED_SECTIONS = {
    "fundraising": ("Issue an official donation receipt", "Reports tied to this area"),
    "fixed-assets": ("Capital cost allowance (Canada)", "Dispose of an asset"),
}

US_COPY_REPLACEMENTS = {
    " — see Capital cost allowance below for the CCA class they can carry.": ".",
    ", and a View linked donation receipt link if one was spawned": "",
    "a donation, grant, or receipt": "a donation or grant",
    "Post, Void, Issue receipt, Reissue and Recognize revenue": "Post, Void and Recognize revenue",
    " A receipt spawned from a donation carries no debit account, so issuing it never re-books the gift — there is no double count.": "",
    "Donations, Grants, and, for registered charities, Donation receipts.": "Donations and Grants.",
    "plus GIFI when your organization files a T2, T5013, or T2125, and Currency": "plus Currency",
    "mapped accounts a GIFI badge, and ": "and ",
    "For a Canadian organization, map the account to a GIFI line — the CRA code it rolls up to on the GIFI statement when you file a T2, T5013, or T2125. ": "",
    ", CRA filing profile,": ",",
    ", GIFI code,": ",",
    "and the CRA GIFI catalog, ": "",
    "(seven in total;": "(six in total;",
    "plus the company profile is": "plus the company profile, is",
    "The report does not appear for Canadian organizations.": "",
    "Payroll is Canadian-only, so the override does nothing for an organization set up for another country.": "",
    "a USD rate of 1.35 means one US dollar is worth 1.35 Canadian dollars": "a CAD rate of 0.74 means one Canadian dollar is worth 0.74 US dollars",
    "in Canada 2:00 a.m. UTC falls on the previous evening — around 10 p.m. in Toronto or 7 p.m. in Vancouver during daylight time": "2:00 a.m. UTC falls on the previous evening in the continental US — around 10 p.m. in New York and 7 p.m. in Los Angeles during daylight time",
}

def us_copy(value: str) -> str:
    for before, after in US_COPY_REPLACEMENTS.items():
        value = value.replace(before, after)
    return value.strip()


def us_blocks(blocks: list[dict[str, object]]) -> list[dict[str, object]]:
    result = []
    for original in blocks:
        block = {key: us_copy(value) if isinstance(value, str) else value for key, value in original.items()}
        if block["type"] == "list":
            items = [us_copy(item) for item in block["items"]]
            items = [item for item in items if not OUT_OF_SCOPE_COPY.search(item)]
            if items:
                result.append({**block, "items": items})
        elif block["type"] == "table":
            rows = [[us_copy(cell) for cell in row] for row in block["rows"]]
            rows = [row for row in rows if not any(OUT_OF_SCOPE_COPY.search(cell) for cell in row)]
            if rows:
                result.append({**block, "rows": rows})
        elif not any(OUT_OF_SCOPE_COPY.search(str(value)) for value in block.values()):
            result.append(block)
    return result


def build_page(path: Path) -> dict[str, object]:
    raw = path.read_text(encoding="utf-8")
    slug = path.name.removeprefix("⚡").removesuffix(".blade.php")
    heading = ""
    layout = re.search(r"<x-pages::docs\.layout\b(?P<attrs>[^>]*)>", raw, re.S)
    if layout:
        heading = attribute(layout.group("attrs"), "heading")
    subheading = ""
    if layout:
        subheading = attribute(layout.group("attrs"), "subheading")
    title = extract_title(raw) or heading or slug.replace("-", " ").title()
    guides = US_GUIDES.get(slug)
    if guides:
        subheading = guides[0][1]
        blocks = [
            block
            for heading_text, body in guides
            for block in ({"type": "heading", "text": heading_text}, {"type": "paragraph", "text": body})
        ]
    else:
        blocks = extract_blocks(raw)
        if slug in US_RETIRED_SECTIONS:
            start, end = US_RETIRED_SECTIONS[slug]
            headings = {block["text"]: index for index, block in enumerate(blocks) if block["type"] == "heading"}
            del blocks[headings[start]:headings[end]]
        blocks = us_blocks(blocks)
        if OUT_OF_SCOPE_COPY.search(subheading):
            subheading = ""
    paragraphs = [
        str(block["text"])
        for block in blocks
        if block["type"] in {"paragraph", "callout"}
    ]
    for block in blocks:
        if block["type"] == "list":
            paragraphs.extend(str(item) for item in block["items"])
    return {
        "slug": slug,
        "title": title,
        "heading": heading or title,
        "subheading": subheading,
        "paragraphs": paragraphs,
        "blocks": blocks,
    }


def main() -> None:
    sources = sorted(SOURCE.glob("⚡*.blade.php"))
    if not sources:
        sys.exit(f"no documentation sources found under {SOURCE}")
    pages = [build_page(path) for path in sources if path.name.removeprefix("⚡").removesuffix(".blade.php") not in RETIRED_PAGES]
    lines = [
        "// Generated from resources/views/pages/docs by migration/build_docs.py.",
        "// Keep the manual copy in sync.",
        "export type DocBlock =",
        "  | { type: 'heading'; text: string }",
        "  | { type: 'subheading'; text: string }",
        "  | { type: 'paragraph'; text: string }",
        "  | { type: 'list'; ordered: boolean; items: string[] }",
        "  | { type: 'table'; columns: string[]; rows: string[][] }",
        "  | { type: 'figure'; src: string; alt: string; caption: string }",
        "  | { type: 'callout'; kind: string; heading: string; text: string }",
        "  | { type: 'code'; text: string }",
        "",
        "export interface DocPage {",
        "  slug: string",
        "  title: string",
        "  heading: string",
        "  subheading: string",
        "  paragraphs: string[]",
        "  blocks: DocBlock[]",
        "}",
        "",
        "export const docPages: DocPage[] = ",
        json.dumps(pages, ensure_ascii=False, indent=2) + ";",
        "",
        "export const docBySlug = new Map(docPages.map((page) => [page.slug, page]))",
        "",
    ]
    TARGET.parent.mkdir(parents=True, exist_ok=True)
    TARGET.write_text("\n".join(lines), encoding="utf-8")
    print(f"wrote {TARGET} with {len(pages)} pages")


if __name__ == "__main__":
    main()
