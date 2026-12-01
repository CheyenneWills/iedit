package main

import (
    "os"
    "regexp"
    "strings"
    "testing"
)

// helpHere makes the help read the source tree's docs (not an installed
// copy's).
func helpHere(t *testing.T) {
    d, _ := os.Getwd()
    old := progDirCache
    progDirCache = d
    t.Setenv("IEDIT_CONFIG_PATH", t.TempDir())
    t.Cleanup(func() { progDirCache = old })
}

// Every HELP the guide mentions shows something.
func TestGuideReferences(t *testing.T) {
    edInit()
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
        v := &View{fd: &FData{}}
        if _, ok := cmdHelp(v, a); !ok || len(v.msgs) == 0 {
            t.Errorf("HELP %s: %v", a, v.msgs)
        }
    }
}

// HELP GUIDE words: the section whose heading starts with them.
func TestGuideSections(t *testing.T) {
    edInit()
    helpHere(t)
    for _, c := range [][2]string{{"FINDING", "FINDING"}, {"BLOCKS", "BLOCKS AND THE CLIPBOARD"},
        {"YOUR OWN KEYS", "YOUR OWN KEYS"}, {"XEDIT", "FOR XEDIT USERS"}, {"SHOWING PART", "SHOWING PART OF A FILE"}} {
        v := &View{fd: &FData{}}
        if _, ok := cmdHelp(v, "GUIDE "+c[0]); !ok || len(v.msgs) == 0 || v.msgs[0] != c[1] {
            t.Errorf("HELP GUIDE %s: %q", c[0], v.msgs)
        }
    }
    v := &View{fd: &FData{}}
    cmdHelp(v, "TOPICS")
    if len(v.msgs) < 2 || strings.TrimSpace(v.msgs[1]) != "GUIDE" {
        t.Errorf("HELP TOPICS: GUIDE not first: %q", v.msgs)
    }
}
