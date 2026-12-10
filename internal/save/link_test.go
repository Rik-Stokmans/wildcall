package save

import (
	"path/filepath"
	"testing"
)

func TestLinkedDirLayout(t *testing.T) {
	root := t.TempDir()
	d, err := LinkedDir(root, "0123456789abcdef", "Sam")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "servers", "0123456789abcdef", NameKey("sam")); d != want {
		t.Fatalf("dir %s, want %s", d, want)
	}
	if len(NameKey("Sam")) != 16 || NameKey("Sam") != NameKey(" sam ") || NameKey("Sam") == NameKey("Sam 2") {
		t.Fatalf("name keys: %q %q %q", NameKey("Sam"), NameKey(" sam "), NameKey("Sam 2"))
	}
	for _, bad := range []string{"", "../../etc", "0123456789ABCDEF", "0123456789abcde", "0123456789abcdef0", "0123456789abcdeg"} {
		if _, err := LinkedDir(root, bad, "Sam"); err == nil {
			t.Errorf("server id %q accepted", bad)
		}
	}
	if _, err := LinkedDir(root, "0123456789abcdef", "  "); err == nil {
		t.Error("empty name accepted")
	}
}

func TestLinkRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ReadLink(dir) != nil {
		t.Fatal("link from an empty dir")
	}
	key := NewAdventureKey()
	if len(key) != 32 || key == NewAdventureKey() {
		t.Fatalf("adventure key %q", key)
	}
	f := testFile()
	f.Link = &Link{ServerID: "0123456789abcdef", ServerName: "Rik's valley", Addr: "127.0.0.1:47800", Name: "Sam", AdventureKey: key}
	if err := st.Save(f); err != nil {
		t.Fatal(err)
	}
	if l := ReadLink(dir); l == nil || *l != *f.Link {
		t.Fatalf("ReadLink %+v", l)
	}
	g, status, _, err := st.Load()
	if err != nil || status != Loaded || g.Link == nil || *g.Link != *f.Link {
		t.Fatalf("load: %v %v %+v", err, status, g)
	}
	// A single-player save has no link.
	f.Link = nil
	if err := st.Save(f); err != nil {
		t.Fatal(err)
	}
	if ReadLink(dir) != nil {
		t.Fatal("single-player save reads as linked")
	}
}
