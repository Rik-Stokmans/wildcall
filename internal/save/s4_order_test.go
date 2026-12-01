package save

import (
	"os"
	"strings"
	"testing"
)

// [S4] An autosave encoded before the quit's save but written after it must not
// replace the newer save (the position on Continue was half a minute old).
func TestOlderWriteNeverReplacesNewer(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := st.Stamp()
	newer := st.Stamp()
	if err := st.WriteAt(newer, []byte(`{"pos":"newer"}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.WriteAt(old, []byte(`{"pos":"older"}`)); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(st.Path())
	if !strings.Contains(string(data), "newer") {
		t.Fatalf("save.json holds %s, want the newer data", data)
	}
	// Write (no stamp) always counts as newest.
	if err := st.Write([]byte(`{"pos":"plain"}`)); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(st.Path())
	if !strings.Contains(string(data), "plain") {
		t.Fatalf("save.json holds %s", data)
	}
}
