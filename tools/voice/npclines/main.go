// Command npclines prints every sentence a person can say in a conversation, as JSON,
// for the voice generator's people mode (node tools/voice/generate.mjs --npc) and for
// review (docs/contract.md §13b):
//
//	go run ./tools/voice/npclines            # [{"id","speaker","text"}, …] (pretty)
//	go run ./tools/voice/npclines -compact   # one line of JSON
//	go run ./tools/voice/npclines -stats     # lines, words and characters per speaker
//
// The list is content.SpokenLines; id is the first 16 hex characters of the SHA-256
// of the exact text, as for the narrator.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/content"
)

type line struct {
	ID      string `json:"id"`
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

func lineID(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])[:16]
}

func main() {
	compact := flag.Bool("compact", false, "print compact JSON")
	stats := flag.Bool("stats", false, "print counts per speaker instead of the lines")
	flag.Parse()

	var out []line
	for _, l := range content.SpokenLines() {
		out = append(out, line{ID: lineID(l.Text), Speaker: l.Speaker, Text: l.Text})
	}
	if *stats {
		type tally struct{ lines, words, chars int }
		per := map[string]*tally{}
		var order []string
		var all tally
		for _, l := range out {
			if per[l.Speaker] == nil {
				per[l.Speaker] = &tally{}
				order = append(order, l.Speaker)
			}
			w := len(strings.Fields(l.Text))
			per[l.Speaker].lines++
			per[l.Speaker].words += w
			per[l.Speaker].chars += len(l.Text)
			all.lines++
			all.words += w
			all.chars += len(l.Text)
		}
		for _, s := range order {
			t := per[s]
			fmt.Printf("%-8s %5d lines %7d words %8d characters\n", s, t.lines, t.words, t.chars)
		}
		fmt.Printf("%-8s %5d lines %7d words %8d characters\n", "total", all.lines, all.words, all.chars)
		return
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if !*compact {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, "npclines:", err)
		os.Exit(1)
	}
}
