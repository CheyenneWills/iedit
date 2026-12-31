#!/usr/bin/env python3
"""A fake language server for the screen tests (tests/config/lsp/fake.json).

Diagnostics: an error on each BAD in a line, a warning on each "warn".
Hover: the word at the position.  Definition: the first line the word is
on (for a word starting "multi", every line but the last, the use, as
LocationLinks, the first twice).  References: every line it is on.  After initialized it asks for its
settings (workspace/configuration) and says what it got (showMessage).
Positions are UTF-16 (it does not offer UTF-8).

Completion: every word in the file but the one being typed, and "alphanumeric", which also adds
a comment line at the top.  Code actions on a line with BAD: replace it
with GOOD (an edit), and delete the line (a command: the server sends
the change back as workspace/applyEdit).  Rename: the word everywhere in
the file and in other.fake beside it.  Formatting: runs of blanks become
one, and trailing blanks go (in the range given, for range
formatting).  Signature help: for the call the cursor is
in, NAME(int first, char *second) (the parameter by its commas) and
NAME(void).

Semantic tokens (full): words starting p_ are parameters, T_ types, f_
functions being defined, c_ functions called, v_ variables (UTF-16
positions, relative as LSP has them).

Document highlight: every place the word at the position is, kind 3
(written) where "=" (not "==") follows it, else 2 (read).  Inactive
regions (clangd's extension, if the client says it takes them): each run
of lines starting with "~", sent with the diagnostics.
"""
import os
import json
import re
from urllib.parse import unquote
import sys

docs = {}
next_id = 1000
inactive_ok = False


def send(msg):
    msg["jsonrpc"] = "2.0"
    body = json.dumps(msg).encode("utf-8")
    sys.stdout.buffer.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
    sys.stdout.buffer.flush()


def receive():
    n = None
    while True:
        line = sys.stdin.buffer.readline()
        if not line:
            return None
        line = line.strip()
        if not line:
            break
        if line.lower().startswith(b"content-length:"):
            n = int(line.split(b":")[1])
    return json.loads(sys.stdin.buffer.read(n).decode("utf-8"))


def u16(s):
    return len(s.encode("utf-16-le")) // 2


def publish(uri):
    diags = []
    for i, line in enumerate(docs[uri].split("\n")):
        for word, sev, text in (("BAD", 1, "BAD is bad"),
                                ("warn", 2, "a warning")):
            for m in re.finditer(word, line):
                c = u16(line[:m.start()])
                diags.append({"range": {"start": {"line": i, "character": c},
                                        "end": {"line": i,
                                                "character": c + len(word)}},
                              "severity": sev, "source": "fake",
                              "message": text})
    send({"method": "textDocument/publishDiagnostics",
          "params": {"uri": uri, "diagnostics": diags}})
    if inactive_ok:
        regions, start = [], None
        lines = docs[uri].split("\n")
        for i, line in enumerate(lines + [""]):
            if line.startswith("~"):
                if start is None:
                    start = i
            elif start is not None:
                regions.append({"start": {"line": start, "character": 0},
                                "end": {"line": i, "character": 0}})
                start = None
        send({"method": "textDocument/inactiveRegions",
              "params": {"textDocument": {"uri": uri},
                         "regions": regions}})


def word_at(uri, pos):
    line = docs[uri].split("\n")[pos["line"]]
    # (a UTF-16 offset to a Python index)
    i, n = 0, 0
    while i < len(line) and n < pos["character"]:
        n += u16(line[i])
        i += 1
    for m in re.finditer(r"\w+", line):
        if m.start() <= i < m.end():
            return m.group(0)
    return None


SEM_TYPES = ["parameter", "type", "function", "variable", "keyword"]
SEM_MODS = ["declaration", "definition"]
SEM_PREFIX = {"p_": (0, 0), "T_": (1, 0), "f_": (2, 2), "c_": (2, 0),
              "v_": (3, 0)}


def sem_tokens(uri):
    data, pl, pc = [], 0, 0
    for i, line in enumerate(docs[uri].split("\n")):
        for m in re.finditer(r"\w+", line):
            t = SEM_PREFIX.get(m.group(0)[:2])
            if t is None:
                continue
            c = u16(line[:m.start()])
            data += [i - pl, c - pc if i == pl else c, u16(m.group(0)),
                     t[0], t[1]]
            pl, pc = i, c
    return data


def offset(text, pos):
    """The index in text of an LSP position (UTF-16 characters)."""
    lines = text.split("\n")
    i = sum(len(l) + 1 for l in lines[:pos["line"]])
    if pos["line"] >= len(lines):
        return len(text)
    line, n, k = lines[pos["line"]], 0, 0
    while k < len(line) and n < pos["character"]:
        n += u16(line[k])
        k += 1
    return i + k


def apply_change(text, c):
    """A didChange content change applied: a range, else the whole text."""
    if "range" not in c:
        return c["text"]
    a = offset(text, c["range"]["start"])
    b = offset(text, c["range"]["end"])
    return text[:a] + c["text"] + text[b:]


def rng(l1, c1, l2, c2):
    return {"start": {"line": l1, "character": c1},
            "end": {"line": l2, "character": c2}}


def places(uri, word):
    out = []
    for i, line in enumerate(docs[uri].split("\n")):
        for m in re.finditer(r"\b%s\b" % re.escape(word), line):
            c = u16(line[:m.start()])
            out.append({"uri": uri,
                        "range": {"start": {"line": i, "character": c},
                                  "end": {"line": i, "character": c + u16(word)}}})
    return out


while True:
    msg = receive()
    if msg is None:
        break
    method = msg.get("method")
    params = msg.get("params") or {}
    if method == "initialize":
        inactive_ok = bool(params.get("capabilities", {})
                           .get("textDocument", {})
                           .get("inactiveRegionsCapabilities", {})
                           .get("inactiveRegions"))
        send({"id": msg["id"], "result": {"capabilities": {
            "documentHighlightProvider": True,
            "textDocumentSync": {"openClose": True, "change": 2},
            "hoverProvider": True,
            "definitionProvider": True, "referencesProvider": True,
            "completionProvider": {}, "codeActionProvider": True,
            "signatureHelpProvider": {"triggerCharacters": ["(", ","]},
            "renameProvider": True, "documentFormattingProvider": True,
            "documentRangeFormattingProvider": True,
            "semanticTokensProvider": {
                "legend": {"tokenTypes": SEM_TYPES,
                           "tokenModifiers": SEM_MODS},
                "full": True},
            "executeCommandProvider": {"commands": ["fake.deleteLine"]}}}})
    elif method == "initialized":
        send({"id": next_id, "method": "workspace/configuration",
              "params": {"items": [{"section": "fake.greeting"}]}})
    elif method is None and msg.get("id") == 1000:
        send({"method": "window/showMessage",
              "params": {"type": 2, "message": "greeting is %r" %
                         (msg.get("result") or [None])[0]}})
    elif method == "textDocument/didOpen":
        d = params["textDocument"]
        docs[d["uri"]] = d["text"]
        publish(d["uri"])
    elif method == "textDocument/didChange":
        uri = params["textDocument"]["uri"]
        for c in params["contentChanges"]:
            docs[uri] = apply_change(docs[uri], c)
        publish(uri)
    elif method == "textDocument/hover":
        w = word_at(params["textDocument"]["uri"], params["position"])
        send({"id": msg["id"], "result": None if w is None else
              {"contents": {"kind": "markdown",
                            "value": "```\nword %s\n```\nat line %d" %
                            (w, params["position"]["line"] + 1)}}})
    elif method in ("textDocument/definition", "textDocument/references"):
        uri = params["textDocument"]["uri"]
        w = word_at(uri, params["position"])
        p = places(uri, w) if w else []
        if method.endswith("references"):
            r = p
        elif w and w.startswith("multi"):
            last = len(docs[uri].rstrip("\n").split("\n")) - 1
            p = [x for x in p if x["range"]["start"]["line"] != last]
            r = [{"targetUri": x["uri"], "targetRange": x["range"],
                  "targetSelectionRange": x["range"]} for x in p[:1] + p]
        else:
            r = p[:1]
        send({"id": msg["id"], "result": r})
    elif method == "textDocument/completion":
        uri = params["textDocument"]["uri"]
        pos = params["position"]
        line = docs[uri].split("\n")[pos["line"]]
        typed = re.search(r"\w*$", line[:pos["character"]]).group(0)
        # (not the word being typed itself)
        words = sorted(set(re.findall(r"\w+", docs[uri])) - {typed})
        items = [{"label": w, "kind": 6, "detail": "word"} for w in words]
        items.append({"label": "alphanumeric", "kind": 3, "detail": "func",
                      "insertText": "alphanumeric()",
                      "additionalTextEdits": [{"range": rng(0, 0, 0, 0),
                          "newText": "// uses alphanumeric\n"}]})
        send({"id": msg["id"], "result": {"isIncomplete": False,
                                          "items": items}})
    elif method == "textDocument/signatureHelp":
        uri = params["textDocument"]["uri"]
        pos = params["position"]
        before = docs[uri].split("\n")[pos["line"]][:pos["character"]]
        # the innermost "(" not closed before the cursor, and the name
        depth, at = 0, None
        for i in range(len(before) - 1, -1, -1):
            if before[i] == ")":
                depth += 1
            elif before[i] == "(":
                if depth == 0:
                    at = i
                    break
                depth -= 1
        m = re.search(r"(\w+)\s*$", before[:at]) if at is not None else None
        if not m:
            send({"id": msg["id"], "result": None})
        else:
            label = m.group(1) + "(int first, char *second)"
            n = before[at + 1:].count(",")
            # (one parameter's label as text, the other as offsets)
            s2 = label.index("char")
            send({"id": msg["id"], "result": {
                "signatures": [{"label": label, "parameters": [
                    {"label": "int first", "documentation": "the first"},
                    {"label": [s2, s2 + len("char *second")],
                     "documentation": {"kind": "markdown",
                                       "value": "the **second**"}}]},
                    {"label": m.group(1) + "(void)"}],
                "activeSignature": 0, "activeParameter": n}})
    elif method == "textDocument/codeAction":
        uri = params["textDocument"]["uri"]
        n = params["range"]["start"]["line"]
        line = docs[uri].split("\n")[n]
        acts = []
        if "BAD" in line:
            c = u16(line[:line.index("BAD")])
            acts.append({"title": "Replace BAD with GOOD", "kind": "quickfix",
                         "edit": {"changes": {uri: [{"range":
                             rng(n, c, n, c + 3), "newText": "GOOD"}]}}})
            acts.append({"title": "Delete the line", "kind": "quickfix",
                         "command": {"title": "Delete the line",
                                     "command": "fake.deleteLine",
                                     "arguments": [uri, n]}})
        send({"id": msg["id"], "result": acts})
    elif method == "workspace/executeCommand":
        uri, n = params["arguments"]
        next_id += 1
        send({"id": next_id, "method": "workspace/applyEdit",
              "params": {"edit": {"documentChanges": [{
                  "textDocument": {"uri": uri, "version": None},
                  "edits": [{"range": rng(n, 0, n + 1, 0),
                             "newText": ""}]}]}}})
        send({"id": msg["id"], "result": None})
    elif method == "textDocument/rename":
        uri = params["textDocument"]["uri"]
        w = word_at(uri, params["position"])
        changes = {}
        other = os.path.join(os.path.dirname(unquote(uri[7:])), "other.fake")
        ouri = "file://" + other
        if ouri not in docs and os.path.exists(other):
            docs[ouri] = open(other).read()
        for u in (uri, ouri):
            if w and u in docs:
                e = [{"range": p["range"], "newText": params["newName"]}
                     for p in places(u, w)]
                if e:
                    changes[u] = e
        send({"id": msg["id"], "result": {"changes": changes}
              if changes else None})
    elif method in ("textDocument/formatting",
                    "textDocument/rangeFormatting"):
        uri = params["textDocument"]["uri"]
        r = params.get("range")
        edits = []
        for i, line in enumerate(docs[uri].split("\n")):
            if r and not r["start"]["line"] <= i <= r["end"]["line"]:
                continue
            new = re.sub(r" +", " ", line).rstrip()
            if new != line:
                edits.append({"range": rng(i, 0, i, u16(line)),
                              "newText": new})
        send({"id": msg["id"], "result": edits})
    elif method == "textDocument/documentHighlight":
        uri = params["textDocument"]["uri"]
        w = word_at(uri, params["position"])
        hs = []
        for p in places(uri, w) if w else []:
            line = docs[uri].split("\n")[p["range"]["start"]["line"]]
            after = line[p["range"]["end"]["character"]:].lstrip()
            kind = 3 if after.startswith("=") and not after.startswith("==") \
                else 2
            hs.append({"range": p["range"], "kind": kind})
        send({"id": msg["id"], "result": hs})
    elif method == "textDocument/semanticTokens/full":
        send({"id": msg["id"],
              "result": {"data": sem_tokens(params["textDocument"]["uri"])}})
    elif method == "shutdown":
        send({"id": msg["id"], "result": None})
    elif method == "exit":
        break
    elif "id" in msg and method:
        send({"id": msg["id"], "result": None})
