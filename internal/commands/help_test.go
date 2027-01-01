package commands_test

import (
    "os"
    "regexp"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/tables"
)

// helpHere makes the help read the source tree's docs (not an installed
// copy's).
func helpHere(t *testing.T) {
    d, _ := os.Getwd()
    old := config.ProgDirCache
    config.ProgDirCache = d
    t.Setenv("IEDIT_CONFIG_PATH", t.TempDir())
    t.Cleanup(func() { config.ProgDirCache = old })
}

// Every HELP the guide mentions shows something.
func TestGuideReferences(t *testing.T) {
    tables.Init()
    helpHere(t)
    b, err := os.ReadFile("docs/guide.md")
    if err != nil {
        t.Fatal(err)
    }
    seen := map[string]bool{}
    for _, m := range regexp.MustCompile("`HELP([^`]*)`").FindAllStringSubmatch(string(b), -1) {
        a := strings.Join(strings.Fields(m[1]), " ")
        if seen[a] || strings.Contains(a, "name") {
            continue
        }
        seen[a] = true
        v := &editor.View{Fd: &editor.FData{}}
        if _, ok := commands.CmdHelp(v, a); !ok || len(v.Msgs) == 0 {
            t.Errorf("HELP %s: %v", a, v.Msgs)
        }
    }
}

// HELP GUIDE words: the section whose heading starts with them.
func TestGuideSections(t *testing.T) {
    tables.Init()
    helpHere(t)
    for _, c := range [][2]string{{"FINDING", "FINDING"}, {"BLOCKS", "BLOCKS AND THE CLIPBOARD"},
        {"YOUR OWN KEYS", "YOUR OWN KEYS"}, {"XEDIT", "FOR XEDIT USERS"}, {"SHOWING PART", "SHOWING PART OF A FILE"}} {
        v := &editor.View{Fd: &editor.FData{}}
        if _, ok := commands.CmdHelp(v, "GUIDE "+c[0]); !ok || len(v.Msgs) == 0 || v.Msgs[0] != c[1] {
            t.Errorf("HELP GUIDE %s: %q", c[0], v.Msgs)
        }
    }
    v := &editor.View{Fd: &editor.FData{}}
    commands.CmdHelp(v, "TOPICS")
    if len(v.Msgs) < 2 || strings.TrimSpace(v.Msgs[1]) != "GUIDE" {
        t.Errorf("HELP TOPICS: GUIDE not first: %q", v.Msgs)
    }
}
