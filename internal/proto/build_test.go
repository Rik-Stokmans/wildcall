package proto

import (
	"encoding/json"
	"runtime/debug"
	"strings"
	"testing"
)

func TestDetectBuild(t *testing.T) {
	info := func(main string, kv ...string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			bi := &debug.BuildInfo{Main: debug.Module{Version: main}}
			for i := 0; i+1 < len(kv); i += 2 {
				bi.Settings = append(bi.Settings, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
			}
			return bi, true
		}
	}
	cases := []struct {
		name, override string
		read           func() (*debug.BuildInfo, bool)
		want           string
	}{
		{"override", "v0.1.0-abc", info("(devel)", "vcs.revision", "0123456789"), "v0.1.0-abc"},
		{"revision", "", info("(devel)", "vcs.revision", "0123456789abcdef"), "0123456"},
		{"dirty", "", info("(devel)", "vcs.revision", "0123456789abcdef", "vcs.modified", "true"), "0123456+dirty"},
		{"module version", "", info("v0.2.0"), "v0.2.0"},
		{"devel", "", info("(devel)"), "dev"},
		{"none", "", func() (*debug.BuildInfo, bool) { return nil, false }, "dev"},
	}
	for _, c := range cases {
		if got := detectBuild(c.override, c.read); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if BuildInfo() == "" {
		t.Error("BuildInfo is empty")
	}
}

// The phase 3 fields are optional on the wire: absent when empty, so an older
// client sees the same messages it always did.
func TestPhase3FieldsAreOptional(t *testing.T) {
	for _, v := range []any{Clue{}, Toast{}, RareItemMsg{}, LureMsg{}, Photo{}} {
		b, _ := json.Marshal(v)
		for _, k := range []string{"familiar", "group", "stored", "radius", "life", "apparentScale"} {
			if strings.Contains(string(b), `"`+k+`"`) {
				t.Errorf("%T: empty %s is sent: %s", v, k, b)
			}
		}
	}
	b, _ := json.Marshal(Welcome{Build: "x", AdventureID: "a"})
	for _, k := range []string{`"build":"x"`, `"adventureId":"a"`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("welcome lacks %s", k)
		}
	}
	if strings.Contains(string(b), "saveNotice") {
		t.Error("an empty saveNotice is sent")
	}
}
