package syntax_test

import (
    "strings"
    "testing"

    "iedit/internal/syntax"
)

func TestMdRender(t *testing.T) {
    md := "# Title\n\nSome *words* and **more** with `code_here` and a\n" +
        "[link](http://x.org) and [local](#a).\n\n" +
        "- one item that is long enough to wrap at the width\n  carried on\n- two\n  - nested\n\n" +
        "    verbatim  text\n\n" +
        "| A | B |\n|---|---|\n| x | the b of x |\n|   | more of it |\n\n" +
        "## Next part\n\nText.\n"
    got := strings.Join(syntax.MdRender(md, 30), "\n")
    want := `TITLE
=====

Some words and more with
code_here and a link
(http://x.org) and local.

  - one item that is long
    enough to wrap at the
    width carried on
  - two
    - nested

    verbatim  text

  A  B
  x  the b of x more of it

NEXT PART

Text.`
    if got != want {
        t.Errorf("got:\n%s\nwant:\n%s", got, want)
    }
    for _, l := range syntax.MdRender(md, 30) {
        if len(l) > 30 && !strings.HasPrefix(l, "    ") {
            t.Errorf("too wide: %q", l)
        }
    }
}

func TestMdSection(t *testing.T) {
    md := "# G\n\nintro\n\n## Finding\n\nfind\n\n### Deeper\n\nd\n\n## Blocks and the clipboard\n\nb\n\n```\n## not a heading\n```\n\n## Last\n"
    for _, c := range [][2]string{{"FINDING", "## Finding\n\nfind\n\n### Deeper\n\nd\n"},
        {"BLOCKS", "## Blocks and the clipboard\n\nb\n\n```\n## not a heading\n```\n"},
        {"clipboard", "## Blocks and the clipboard\n\nb\n\n```\n## not a heading\n```\n"}} {
        if got, ok := syntax.MdSection(md, strings.Fields(c[0])); !ok || got != c[1] {
            t.Errorf("mdSection(%s) = %q, %v", c[0], got, ok)
        }
    }
    if _, ok := syntax.MdSection(md, []string{"NOWHERE"}); ok {
        t.Error("found what is not there")
    }
}

func TestMdTablePipe(t *testing.T) {
    got := syntax.MdRender("| T | M |\n|---|---|\n| `/a/ \\| /b/` | either |\n", 40)
    if len(got) != 2 || got[1] != "  /a/ | /b/  either" {
        t.Errorf("%q", got)
    }
}
