package field

import (
	"strconv"
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// What a guess is worth (round 8, R2; lead decision b: seeing is the payoff).
//
// A name is earned. An identification made on thin evidence is not refused, but it is
// not a species either: the game first says what would help ("Listen longer (hold F)",
// "Get a look at it"), and if the player insists the guess is pencilled into the
// journal as "heard, unconfirmed: Blackcap?". A pencilled guess does not count toward
// species totals, ranks or quests and pays a token XP at most; it is confirmed (full
// XP, counts) as soon as the evidence becomes strong, and a wrong one is corrected.
//
// Strong evidence is any one of:
//   - the named species reaches ThinConfidence in the candidate table (a proper look);
//   - a rated photograph or recording of the bird (the player has it on file);
//   - its song heard well: pitch, pattern and habitat noted, and at least
//     WellHeardPhrases phrases of its song heard with F, facing it, at a fair strength
//     or better. The game is sound-led and the night depends on this: a voice listened
//     to properly is a real identification even at a low table percentage.
const (
	// ThinConfidence (%): below this the named species is a guess, not a name.
	ThinConfidence = 60
	// WellHeardPhrases: phrases of the song heard well before a voice alone names a bird.
	WellHeardPhrases = 2
	// PencilXP is the token XP for pencilling a guess in (once per mystery).
	PencilXP = 5

	// A phrase counts as heard well when the listener holds F, faces the voice within
	// wellHeardCone (radians either side) and hears it at least "Fair".
	wellHeardCone = 0.8 // ≈ 46°
)

// HeardWell reports whether this hearing is one phrase of the bird's song listened to
// properly: focused (F), its primary call, at least "Fair", the listener facing it.
// yaw is the listener's heading (proto.Pose.Yaw).
func (h *Heard) HeardWell(yaw float32) bool {
	if !h.focus || !h.Primary || h.Loudness < strengthFair {
		return false
	}
	return absf(wrapPi(h.truth-yaw)) <= wellHeardCone
}

// Focused reports whether the call was heard while listening with F.
func (h *Heard) Focused() bool { return h.focus }

// SoundComplete reports whether the voice's pitch, pattern and habitat are all noted.
func SoundComplete(ev map[string]string) bool {
	return ev["pitch"] != "" && ev["pattern"] != "" && ev["habitat"] != ""
}

// StrongEvidence reports whether evidence is enough to name a bird outright (see the
// block comment above). conf is the named species' confidence (%), wellHeard the
// number of song phrases heard well, documented whether a rated photo or recording of
// the bird is on file.
func StrongEvidence(ev map[string]string, conf, wellHeard int, documented bool) bool {
	switch {
	case documented:
		return true
	case conf >= ThinConfidence && EvidenceCount(ev) >= MinEvidence:
		return true
	case SoundComplete(ev) && wellHeard >= WellHeardPhrases:
		return true
	}
	return false
}

// ThinAdvice is the one calm line that says what would turn a guess into a name.
func ThinAdvice(ev map[string]string, wellHeard int) string {
	heard := ev["pitch"] != "" || ev["pattern"] != ""
	seen := false
	for _, k := range core.EvidenceKeys {
		switch k {
		case "pitch", "pattern", "habitat":
		default:
			if ev[k] != "" {
				seen = true
			}
		}
	}
	switch {
	case heard && !seen && wellHeard == 0:
		return "Listen longer (hold F), facing the voice, close enough to hear it well, or get a look at it."
	case heard && !seen:
		return "Listen a little longer (hold F) until you have its pitch, its pattern and where it sings, or get a look at it."
	case seen && !CertainEvidence(ev):
		return "Get a look at it: its colours or a mark would settle it. Listening to it (hold F) helps too."
	}
	return "Get a longer look at it, or listen to it (hold F): one more clear detail would settle it."
}

// ---------------------------------------------------------------------------
// Mystery titles

// MysteryTitle is a mystery's name in the player's terms, from its best clues ("The
// very high trill in the shrubs", "The small brown finch-like bird"), replacing the
// old letters ("Unknown bird K") everywhere the mystery is shown. Only what the
// player has noted is used; seen says whether the bird has been seen (for the title
// of a bird with nothing noted yet).
func MysteryTitle(ev map[string]string, seen bool) string {
	hab := habitatPhrase(ev["habitat"])
	if ev["size"] != "" || ev["shape"] != "" || ev["primary"] != "" {
		var w []string
		if v := ev["size"]; v != "" {
			w = append(w, words(v))
		}
		if v := ev["primary"]; v != "" {
			w = append(w, words(v))
		}
		switch shape := words(ev["shape"]); {
		case shape == "":
			w = append(w, "bird")
		case strings.HasSuffix(shape, "bird"):
			w = append(w, shape)
		default:
			w = append(w, shape+"-like bird")
		}
		t := "The " + strings.Join(w, " ")
		if ev["shape"] == "" && ev["primary"] == "" && hab != "" {
			t += " " + hab
		}
		return t
	}
	if ev["pitch"] != "" || ev["pattern"] != "" {
		var w []string
		if v := ev["pitch"]; v != "" {
			w = append(w, words(v))
		}
		w = append(w, patternNoun(ev["pattern"]))
		if hab != "" {
			w = append(w, hab)
		}
		return "The " + strings.Join(w, " ")
	}
	if v := ev["flight"]; v != "" {
		t := "The " + words(v) + " flier"
		if hab != "" {
			t += " " + hab
		}
		return t
	}
	if hab != "" {
		if seen {
			return "A bird " + hab
		}
		return "A voice " + hab
	}
	if seen {
		return "An unfamiliar bird"
	}
	return "An unfamiliar voice"
}

// TitleSettled reports whether evidence is enough for a mystery's lasting title: a
// full voice (pitch and pattern) or a look at its shape or main colour. [S2]
func TitleSettled(ev map[string]string) bool {
	return (ev["pitch"] != "" && ev["pattern"] != "") || ev["shape"] != "" || ev["primary"] != ""
}

// DistinctTitle makes a title unique among taken ones without a bare number: the
// second alike is "Another …", then "A third …" up to "A fifth …"; only beyond that a
// number in brackets. [S2]
func DistinctTitle(t string, taken func(string) bool) string {
	if !taken(t) {
		return t
	}
	rest := t
	for _, a := range [...]string{"The ", "An ", "A "} {
		if strings.HasPrefix(t, a) {
			rest = t[len(a):]
			break
		}
	}
	for _, lead := range [...]string{"Another ", "A third ", "A fourth ", "A fifth "} {
		if c := lead + rest; !taken(c) {
			return c
		}
	}
	for n := 6; ; n++ {
		if c := t + " (" + strconv.Itoa(n) + ")"; !taken(c) {
			return c
		}
	}
}

func words(v string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(v), "_", " "))
}

var habitatPhrases = map[string]string{
	"ocean": "over the sea", "beach": "on the shore", "meadow": "in the meadow", "woodland": "in the woods",
	"conifer": "in the pines", "marsh": "in the reeds", "river": "by the water", "alpine": "on the slopes",
	"cliff": "on the cliffs", "snow": "on the snow", "shrub": "in the shrubs",
}

func habitatPhrase(key string) string { return habitatPhrases[words(key)] }

var patternNouns = map[string]string{
	"repeated": "repeated call", "trill": "trill", "melodic": "song", "single": "single note", "harsh": "harsh call",
	"drumming": "drumming", "booming": "booming call", "whistle": "whistle", "chatter": "chatter", "laughing": "laughing call",
}

func patternNoun(p string) string {
	p = words(p)
	if n, ok := patternNouns[p]; ok {
		return n
	}
	if p == "" {
		return "call"
	}
	return p + " call"
}
