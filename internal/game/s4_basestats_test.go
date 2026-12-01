package game

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// [S4] The Character page hides stats a new naturalist starts with; its copy of the
// base stats (web/js/ui/menu/charstats.js BASE_STATS) must match core.BaseStats.
func TestCharacterPageBaseStatsMatch(t *testing.T) {
	src, err := os.ReadFile("../../web/js/ui/menu/charstats.js")
	if err != nil {
		t.Skip("web sources not found:", err)
	}
	s := string(src)
	i := strings.Index(s, "BASE_STATS = Object.freeze({")
	j := strings.Index(s[i:], "});")
	if i < 0 || j < 0 {
		t.Fatal("BASE_STATS block not found")
	}
	js := map[string]float64{}
	for _, m := range regexp.MustCompile(`(\w+):\s*([0-9.]+)`).FindAllStringSubmatch(s[i:i+j], -1) {
		v, _ := strconv.ParseFloat(m[2], 64)
		js[m[1]] = v
	}
	raw, _ := json.Marshal(core.BaseStats())
	var gov map[string]any
	_ = json.Unmarshal(raw, &gov)
	for k, v := range gov {
		f, ok := v.(float64)
		if !ok {
			continue
		}
		if math.Abs(f-js[k]) > 1e-6 {
			t.Errorf("%s: Go base %v, charstats.js %v", k, f, js[k])
		}
	}
}
