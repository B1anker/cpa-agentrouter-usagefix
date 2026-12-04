#!/usr/bin/env python3
"""Connect the installed CPA v8 provider editor to AgentRouter discovery and testing."""

import argparse
import os
import re
import shutil
import stat
import tempfile
from pathlib import Path

MARKER = "/* agentrouter-catalog integration */"
END_MARKER = "/* end agentrouter-catalog integration */"
SCRIPT_START = '<script type="module" crossorigin>'
IDENTIFIER = r"[A-Za-z_$][\w$]*"
CODEX_BRANCH = re.compile(
    rf"else if\((?P<brand>{IDENTIFIER})===`codex`\|\|(?P=brand)===`meta`\|\|(?P=brand)===`xai`\)"
    rf"(?P<result>{IDENTIFIER})=await (?P<helper>{IDENTIFIER})\.fetchV1ModelsViaApiCall\("
    rf"(?P<base>{IDENTIFIER}),(?P<key>{IDENTIFIER}),(?P<headers>{IDENTIFIER}),"
    rf"(?P<context>{IDENTIFIER})\.authIndex,(?P=context)\.proxyUrl\);"
)
TRANSPORT = re.compile(
    rf"(?P<factory>{IDENTIFIER})=(?P<argument>{IDENTIFIER})=>\(\{{request:async\([^)]*\)\=>\{{"
    rf"[^}}]{{0,600}}\.post\(`/requests/api-call`.*?\}}\}}\),"
    rf"{IDENTIFIER}=(?P=factory)\((?P<client>{IDENTIFIER})\),"
    rf"{IDENTIFIER}={IDENTIFIER}=>(?P=factory)\((?P=client)\.captureConnection"
)
FORMATTER = re.compile(
    rf"async fetchV1ModelsViaApiCall\([^)]*\)\{{.{{0,850}}?return (?P<format>{IDENTIFIER})\("
    rf"{IDENTIFIER}\.body\?\?{IDENTIFIER}\.bodyText,\{{dedupe:!0\}}\)\}}"
)
CODEX_TEST = re.compile(
    rf"if\((?P<brand>{IDENTIFIER})!==`codex`&&(?P=brand)!==`meta`&&(?P=brand)!==`xai`\)return;"
    rf".{{0,1600}}?(?P<request>await {IDENTIFIER}\(\{{authIndex:{IDENTIFIER},"
    rf"proxy_url:(?P<proxy>{IDENTIFIER}),method:`POST`,url:(?P<url>{IDENTIFIER}),header:(?P<headers>{IDENTIFIER}),"
    rf"data:JSON\.stringify\(\{{model:(?P<model>{IDENTIFIER}),input:`Hi`,stream:!1\}}\)\}},(?P<saved_proxy>{IDENTIFIER})\))"
)
GEMINI_TEST = re.compile(
    rf"if\((?P<brand>{IDENTIFIER})!==`gemini`&&(?P=brand)!==`interactions`\)return;"
    rf".{{0,1600}}?(?P<request>await {IDENTIFIER}\(\{{authIndex:{IDENTIFIER},"
    rf"proxy_url:(?P<proxy>{IDENTIFIER}),method:`POST`,url:(?P<url>{IDENTIFIER}),header:(?P<headers>{IDENTIFIER}),"
    rf"data:JSON\.stringify\((?P=brand)===`interactions`\?{IDENTIFIER}\((?P<model>{IDENTIFIER})\)"
    rf":\{{contents:\[\{{parts:\[\{{text:`Hi`\}}\]\}}\],generationConfig:\{{maxOutputTokens:8\}}\}}"
    rf"\)\}},(?P<saved_proxy>{IDENTIFIER})\))"
)


def single_match(pattern, source):
    matches = list(pattern.finditer(source))
    if len(matches) != 1:
        raise ValueError("Unsupported CPA management bundle: one lookup anchor was expected.")
    return matches[0]


def patch(source, adapter):
    if source.count(SCRIPT_START) != 1:
        raise ValueError("Unsupported CPA management bundle: one module script was expected.")
    transport = single_match(TRANSPORT, source)["client"]
    preamble = SCRIPT_START + "\n" + MARKER + "\n"
    injected = preamble + adapter.rstrip() + "\n" + END_MARKER + "\n"
    if preamble in source:
        start = source.index(preamble)
        if END_MARKER in source:
            end = source.index(END_MARKER, start) + len(END_MARKER) + 1
        else:
            # The first adapter put its helpers immediately before the vendor module.
            old_boundary = re.search(r"\nvar " + IDENTIFIER + r"=Object\.create", source[start:])
            if not old_boundary:
                raise ValueError("Could not locate the original CPA management module.")
            end = start + old_boundary.start() + 1
        updated = source[:start] + injected + source[end:]
    else:
        branch = single_match(CODEX_BRANCH, source)
        formatter = single_match(FORMATTER, source)["format"]
        dispatch = (
            f"else if({branch['brand']}===`codex`&&!{branch['context']}.proxyUrl&&agentRouterCatalogEndpoint({branch['base']}))"
            f"{branch['result']}={formatter}(await pullAgentRouterCatalog("
            f"{transport}.captureConnection(),{branch['key']},{branch['headers']}),{{dedupe:!0}});"
        )
        updated = source[:branch.start()] + dispatch + source[branch.start():]
        updated = updated.replace(SCRIPT_START, injected, 1)

    if "await testAgentRouterCodex(" not in updated:
        test = single_match(CODEX_TEST, updated)
        start, end = test.span("request")
        dispatch = (
            f"({test['brand']}===`codex`&&!{test['proxy']}?.trim()&&!{test['saved_proxy']}?.trim()"
            f"&&agentRouterResponsesEndpoint({test['url']})?await testAgentRouterCodex("
            f"{transport}.captureConnection(),{test['headers']},{test['model']}):{test['request']})"
        )
        updated = updated[:start] + dispatch + updated[end:]
    if "await testAgentRouterGemini(" not in updated:
        test = single_match(GEMINI_TEST, updated)
        start, end = test.span("request")
        dispatch = (
            f"({test['brand']}===`gemini`&&!{test['proxy']}?.trim()&&!{test['saved_proxy']}?.trim()"
            f"&&agentRouterGeminiEndpoint({test['url']},{test['model']})?await testAgentRouterGemini("
            f"{transport}.captureConnection(),{test['headers']},{test['model']}):{test['request']})"
        )
        updated = updated[:start] + dispatch + updated[end:]
    return updated


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("management_html", type=Path)
    args = parser.parse_args()
    path = args.management_html
    source = path.read_text(encoding="utf-8")
    adapter = Path(__file__).with_name("management-catalog.js").read_text(encoding="utf-8")
    try:
        updated = patch(source, adapter)
    except ValueError as error:
        parser.exit(1, str(error) + "\n")
    if updated == source:
        print("AgentRouter management integration already installed.")
        return

    backup = path.with_name(path.name + ".before-agentrouter-catalog")
    if not backup.exists():
        shutil.copy2(path, backup)
    fd, staging = tempfile.mkstemp(prefix=".management-agentrouter-", dir=path.parent)
    staging = Path(staging)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as output:
            output.write(updated)
            os.fchmod(output.fileno(), stat.S_IMODE(path.stat().st_mode))
        os.replace(staging, path)
    finally:
        staging.unlink(missing_ok=True)
    print(f"Updated {path}. Backup: {backup}")


if __name__ == "__main__":
    main()
