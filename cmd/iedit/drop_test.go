package main

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/screen"
    "iedit/internal/testkit"
)

func TestFileLineColAndCLI(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    testkit.WriteFile(t, d+"/plain.txt", "one\ntwo\nthree\nfour\n")
    testkit.WriteFile(t, d+"/a:b.go", "alpha\nbeta\ngamma\n")
    testkit.WriteFile(t, d+"/lit:12", "literal 12\n")
    testkit.WriteFile(t, d+"/lit:12:3", "literal 12:3\n")
    testkit.WriteFile(t, d+"/exist:12", "x1\nx2\nx3\nx4\n")
    os.MkdirAll(d+"/sub", 0755)

    // Exact existing paths are never split.
    for _, p := range []string{"lit:12", "lit:12:3", "sub"} {
        sp := screen.SplitFileLineCol(p)
        testkit.Check(t, "literal "+p, fmt.Sprint(sp.Name, " ", sp.HasPos), p+" false")
    }

    // Standard file:line and file:line:col.
    sp := screen.SplitFileLineCol("plain.txt:3:5")
    testkit.Check(t, "plain:3:5", fmt.Sprint(sp.Name, " ", sp.Line, " ", sp.Col, " ", sp.HasPos), "plain.txt 3 5 true")
    sp = screen.SplitFileLineCol("plain.txt:2")
    testkit.Check(t, "plain:2", fmt.Sprint(sp.Name, " ", sp.Line, " ", sp.Col, " ", sp.HasPos), "plain.txt 2 0 true")
    sp = screen.SplitFileLineCol("a:b.go:7:3")
    testkit.Check(t, "colon in filename", fmt.Sprint(sp.Name, " ", sp.Line, " ", sp.Col, " ", sp.HasPos), "a:b.go 7 3 true")
    // Prefer existing file base ("exist:12") over non-existent "exist".
    sp = screen.SplitFileLineCol("exist:12:4")
    testkit.Check(t, "exist:12 at 4", fmt.Sprint(sp.Name, " ", sp.Line, " ", sp.Col, " ", sp.HasPos), "exist:12 4 0 true")
    // Grep trailing colon on existing file.
    sp = screen.SplitFileLineCol("plain.txt:4:")
    testkit.Check(t, "trailing colon existing", fmt.Sprint(sp.Name, " ", sp.Line, " ", sp.HasPos), "plain.txt 4 true")
    // Non-existent trailing colon or directory:line stays literal.
    for _, raw := range []string{"missing.txt:4:", "sub:10", ":5", "", "plain.txt:abc", "plain.txt:16rFF"} {
        sp = screen.SplitFileLineCol(raw)
        testkit.Check(t, "unsplit "+raw, fmt.Sprint(sp.Name, " ", sp.HasPos), raw+" false")
    }
    // Non-existent new file with :line:col still splits.
    sp = screen.SplitFileLineCol("newfile.txt:10:2")
    testkit.Check(t, "new file :line:col", fmt.Sprint(sp.Name, " ", sp.Line, " ", sp.Col, " ", sp.HasPos), "newfile.txt 10 2 true")

    // +line and +line:col CLI parsing.
    co, ok := screen.ParseCLIArgs([]string{"-nosys", "+10:5", "-noprof", "plain.txt", "a:b.go:2:4", "exist:12", "+3"})
    testkit.Check(t, "parseCLIArgs ok", ok, true)
    testkit.Check(t, "parseCLIArgs flags", fmt.Sprint(co.Nosys, " ", co.Noprof, " ", len(co.Specs)), "true true 3")
    testkit.Check(t, "spec 0", fmt.Sprint(co.Specs[0].Name, " ", co.Specs[0].Line, " ", co.Specs[0].Col), "plain.txt 10 5")
    testkit.Check(t, "spec 1", fmt.Sprint(co.Specs[1].Name, " ", co.Specs[1].Line, " ", co.Specs[1].Col), "a:b.go 2 4")
    testkit.Check(t, "spec 2", fmt.Sprint(co.Specs[2].Name, " ", co.Specs[2].Line, " ", co.Specs[2].Col), "exist:12 3 0")

    co, ok = screen.ParseCLIArgs([]string{"--", "+10", "plain.txt:2:1"})
    testkit.Check(t, "-- stops +line", fmt.Sprint(ok, " ", co.Specs[0].Name, " ", co.Specs[0].HasPos, " ", co.Specs[1].Line, " ", co.Specs[1].Col),
        "true +10 false 2 1")

    co, ok = screen.ParseCLIArgs([]string{"-pick", "+8:2", "sub", "*.txt"})
    testkit.Check(t, "pick + pending", fmt.Sprint(ok, " ", co.Pick, " ", len(co.Specs), " ", co.Pend.Line, " ", co.Pend.Col),
        "true true 2 8 2")

    _, ok = screen.ParseCLIArgs([]string{"-bogus"})
    testkit.Check(t, "unknown flag fails", ok, false)
    co, _ = screen.ParseCLIArgs([]string{"--bogus"})
    testkit.Check(t, "... and says so, as typed", co.Bad, "unknown option --bogus")
    co, _ = screen.ParseCLIArgs([]string{"-p"})
    testkit.Check(t, "-p with no name", co.Bad, "-p needs the profile's name")
    for _, a := range []string{"-h", "-help", "--help"} {
        co, ok = screen.ParseCLIArgs([]string{a})
        testkit.Check(t, a, ok && co.Help, true)
    }
    // (every option the parser takes is in iedit -help)
    for _, o := range []string{"-p ", "-noprof", "-nosys", "-readonly", "-pick", "--remote",
        "--wait", "-version", "-help", "+line", "--  "} {
        testkit.Check(t, "in -help: "+o, strings.Contains(cliHelp, o), true)
    }
}
