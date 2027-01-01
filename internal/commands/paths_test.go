package commands_test

import (
    "os"
    "path/filepath"
    "runtime/debug"
    "testing"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/git"
    "iedit/internal/lsp"
)

// pathResolve: absolute, links followed (.. after a link is the target's
// parent), and parts that do not exist yet kept.
func TestPathResolve(t *testing.T) {
    d, err := filepath.EvalSymlinks(t.TempDir())
    if err != nil {
        t.Fatal(err)
    }
    os.MkdirAll(d+"/real/sub", 0755)
    os.WriteFile(d+"/real/sub/f", nil, 0644)
    os.Symlink(d+"/real/sub", d+"/link")
    for _, c := range [][2]string{
        {d + "/link/f", d + "/real/sub/f"},
        {d + "/link/../x", d + "/real/x"},
        {d + "/link/new/file.txt", d + "/real/sub/new/file.txt"},
        {d + "/real/./sub//f", d + "/real/sub/f"},
        {d + "/missing/../real", d + "/real"},
        {"/", "/"},
    } {
        if got := editor.PathResolve(c[0]); got != c[1] {
            t.Errorf("pathResolve(%q) = %q, want %q", c[0], got, c[1])
        }
    }
    wd, _ := os.Getwd()
    os.Chdir(d)
    defer os.Chdir(wd)
    if got := editor.PathResolve("link/f"); got != d+"/real/sub/f" {
        t.Errorf("relative: %q", got)
    }
}

func TestURIs(t *testing.T) {
    if got := lsp.URI("/a b/c%d.e"); got != "file:///a%20b/c%25d.e" {
        t.Errorf("lspURI = %q", got)
    }
    for _, c := range [][2]string{
        {"file:///a%20b/c%25d.e", "/a b/c%d.e"},
        {"file://localhost/x/y", "/x/y"},
        {"file:///caf%C3%A9", "/café"},
    } {
        if got, ok := lsp.UriPath(c[0]); !ok || got != c[1] {
            t.Errorf("uriPath(%q) = %q, %v", c[0], got, ok)
        }
    }
    for _, u := range []string{"http://x/y", "file://otherhost/x"} {
        if _, ok := lsp.UriPath(u); ok {
            t.Errorf("uriPath(%q) should fail", u)
        }
    }
    p := "/tmp/a b/ünï/[x]#y"
    if got, ok := lsp.UriPath(lsp.URI(p)); !ok || got != p {
        t.Errorf("round trip: %q", got)
    }
}

func TestEpochDate(t *testing.T) {
    for _, c := range [][3]string{
        {"1762041600", "+0000", "2025-11-02"}, // 2025-11-02 00:00 UTC
        {"1762041600", "-0700", "2025-11-01"},
        {"1762041600", "+0530", "2025-11-02"},
        {"1762020000", "+0530", "2025-11-01"}, // 18:00 UTC: 23:30 there
        {"1762021800", "+0530", "2025-11-02"}, // 18:30 UTC: midnight there
        {"0", "+0000", "1970-01-01"},
    } {
        if got := git.EpochDate(c[0], c[1]); got != c[2] {
            t.Errorf("epochDate(%s, %s) = %s, want %s", c[0], c[1], got, c[2])
        }
    }
}

func TestHomePath(t *testing.T) {
    t.Setenv("HOME", "/home/someone")
    for _, c := range [][2]string{
        {"~", "/home/someone"},
        {"~/x/y", "/home/someone/x/y"},
        {"/abs", "/abs"},
        {"rel", "rel"},
        {"~nosuchuser12345/x", "~nosuchuser12345/x"},
    } {
        if got := config.HomePath(c[0]); got != c[1] {
            t.Errorf("homePath(%q) = %q, want %q", c[0], got, c[1])
        }
    }
}

// The configuration is under $XDG_CONFIG_HOME, else ~/.config, on every
// system (not ~/Library on macOS).
func TestConfigDir(t *testing.T) {
    t.Setenv("HOME", "/home/someone")
    t.Setenv("XDG_CONFIG_HOME", "")
    if d, ok := config.ConfigDir(); !ok || d != "/home/someone/.config/iedit" {
        t.Errorf("configDir = %q", d)
    }
    t.Setenv("XDG_CONFIG_HOME", "/cfg")
    if d, _ := config.ConfigDir(); d != "/cfg/iedit" {
        t.Errorf("with XDG_CONFIG_HOME: %q", d)
    }
    t.Setenv("XDG_CONFIG_HOME", "relative") // (ignored, as the spec says)
    if d, _ := config.ConfigDir(); d != "/home/someone/.config/iedit" {
        t.Errorf("relative XDG_CONFIG_HOME: %q", d)
    }
    // stateDir rejects relative XDG_STATE_HOME and empty HOME
    t.Setenv("XDG_STATE_HOME", "rel")
    if s, _ := config.StateDir(); s != "/home/someone/.local/state" {
        t.Errorf("relative XDG_STATE_HOME: %q", s)
    }
    t.Setenv("HOME", "")
    if _, ok := config.StateDir(); ok {
        t.Errorf("empty HOME should fail stateDir")
    }
    // projectDir stops at HOME without checking its parent
    top := t.TempDir()
    home := top + "/home"
    os.MkdirAll(top+"/.iedit", 0o755)
    os.MkdirAll(home+"/sub", 0o755)
    t.Setenv("HOME", home)
    if _, ok := config.ProjectDir(home); ok {
        t.Errorf("projectDir(HOME) climbed above HOME")
    }
    if _, ok := config.ProjectDir(home + "/sub"); ok {
        t.Errorf("projectDir(HOME/sub) climbed above HOME")
    }
}

// The installed files are found from where the program is.
func TestRelDir(t *testing.T) {
    d := t.TempDir()
    os.MkdirAll(d+"/bin", 0755)
    if got := config.RelDir(d+"/bin", "share/iedit", "syntax", "/def"); got != "/def" {
        t.Errorf("nothing installed: %q", got)
    }
    os.MkdirAll(d+"/share/iedit", 0755)
    if got := config.RelDir(d+"/bin", "share/iedit", "syntax", "/def"); got != "/def" {
        t.Errorf("without its mark: %q", got)
    }
    os.MkdirAll(d+"/share/iedit/syntax", 0755)
    os.MkdirAll(d+"/libexec/iedit", 0755)
    if got := config.RelDir(d+"/bin", "share/iedit", "syntax", "/def"); got != d+"/share/iedit" {
        t.Errorf("installed: %q", got)
    }
    if got := config.RelDir(d+"/bin", "libexec/iedit", "", "/def"); got != d+"/libexec/iedit" {
        t.Errorf("libexec: %q", got)
    }
}

func TestBuildVersion(t *testing.T) {
    vcs := func(rev, mod string) []debug.BuildSetting {
        return []debug.BuildSetting{{Key: "vcs.revision", Value: rev}, {Key: "vcs.modified", Value: mod}}
    }
    for _, c := range []struct {
        main string
        set  []debug.BuildSetting
        want string
    }{
        {"v1.2.0", nil, "v1.2.0"},
        {"v1.2.0+dirty", vcs("0123456789abcdef", "true"), "v1.2.0+dirty"},
        {"(devel)", vcs("0123456789abcdef0123", "false"), "0123456789ab"},
        {"v0.0.0-20261120120000-0123456789ab+dirty", vcs("0123456789abcdef", "true"), "0123456789ab-dirty"},
        {"v1.2.1-0.20261120120000-0123456789ab", vcs("0123456789abcdef", "false"), "0123456789ab"},
        {"(devel)", nil, "unknown"},
    } {
        bi := &debug.BuildInfo{Main: debug.Module{Version: c.main}, Settings: c.set}
        if got := config.BuildVersion(bi); got != c.want {
            t.Errorf("buildVersion(%q) = %q, want %q", c.main, got, c.want)
        }
    }
}
