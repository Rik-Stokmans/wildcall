package worldserver

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// The state dir (docs/contract.md MP.6):
//
//	server.json   {version, serverId, name, seed, seedText, dayLen, maxPlayers, createdAt}
//	auth.json     linkauth.Verifier + setAt (0600)
//	password.txt  a generated password, until the host sets one (0600)
//	world.json    {version, savedAt, tick, clock, lures}, written atomically
const (
	serverFile   = "server.json"
	authFile     = "auth.json"
	passwordFile = "password.txt"
	worldFile    = "world.json"

	stateVersion = 1
)

// serverConfig is server.json.
type serverConfig struct {
	Version    int       `json:"version"`
	ServerID   string    `json:"serverId"`
	Name       string    `json:"name"`
	Seed       int64     `json:"seed"`
	SeedText   string    `json:"seedText"`
	DayLen     float32   `json:"dayLen"`
	MaxPlayers int       `json:"maxPlayers"`
	CreatedAt  time.Time `json:"createdAt"`
}

// authRecord is auth.json.
type authRecord struct {
	linkauth.Verifier
	SetAt time.Time `json:"setAt"`
}

// savedLure is a lure kept across restarts.
type savedLure struct {
	Kind   string    `json:"kind"`
	Pos    core.Vec3 `json:"pos"`
	Radius float32   `json:"radius"`
	Life   float32   `json:"life,omitempty"` // s of seed left; 0 = a feeder (lasts)
}

// worldState is world.json.
type worldState struct {
	Version int         `json:"version"`
	SavedAt time.Time   `json:"savedAt"`
	Tick    uint32      `json:"tick"`
	Clock   env.State   `json:"clock"`
	Lures   []savedLure `json:"lures"`
}

// DefaultStateDir is <user config dir>/WildcallServer.
func DefaultStateDir() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no -state given and no user config directory: %w", err)
	}
	return filepath.Join(cfg, "WildcallServer"), nil
}

// writeAtomic writes a file through a temporary file, fsync and rename, so a crash
// leaves either the old or the new content.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil { // make the rename itself durable
		_ = d.Sync()
		d.Close()
	}
	return nil
}

func writeJSON(path string, v any, mode os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'), mode)
}

// readJSON reads a JSON file; ok is false when it does not exist.
func readJSON(path string, v any) (ok bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return true, nil
}

func newServerID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validServerID(id string) bool {
	if len(id) != 16 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}

// seedFor turns -seed text into a seed and its display text, exactly as the local
// engine does for a new adventure (empty = a random world).
func seedFor(text string) (int64, string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return 0, "", err
		}
		var v uint64
		for _, c := range b {
			v = v<<8 | uint64(c)
		}
		sd := int64(v >> 1)
		return sd, strconv.FormatInt(sd, 10), nil
	}
	if r := []rune(text); len(r) > 64 {
		text = string(r[:64])
	}
	return world.SeedFromText(text), text, nil
}

// loadConfig opens (or, on first start, creates) server.json and applies the flags.
func loadConfig(dir string, opt Options, now time.Time, logf func(string, ...any)) (serverConfig, error) {
	var c serverConfig
	path := filepath.Join(dir, serverFile)
	ok, err := readJSON(path, &c)
	if err != nil {
		return c, err
	}
	if ok {
		if c.Version != stateVersion || !validServerID(c.ServerID) {
			return c, fmt.Errorf("%s is not a server.json this build understands", path)
		}
		if opt.Seed != "" {
			if sd, _, _ := seedFor(opt.Seed); sd != c.Seed {
				return c, fmt.Errorf("this state dir already holds the world %q; use a new -state for a new world", c.SeedText)
			}
		}
		if opt.DayLen > 0 && opt.DayLen != c.DayLen {
			logf("note: -daylen %g ignored; this world keeps its day of %g s", opt.DayLen, c.DayLen)
		}
	} else {
		id, err := newServerID()
		if err != nil {
			return c, err
		}
		sd, txt, err := seedFor(opt.Seed)
		if err != nil {
			return c, err
		}
		dl := opt.DayLen
		if dl <= 0 {
			dl = env.DefaultDayLen
		}
		c = serverConfig{Version: stateVersion, ServerID: id, Seed: sd, SeedText: txt, DayLen: dl, CreatedAt: now.UTC()}
		logf("new world: seed %q (%d), day %g s, server id %s", txt, sd, dl, id)
	}
	if opt.Name != "" || c.Name == "" {
		name := opt.Name
		if name == "" {
			name = DefaultName
		}
		clean, ok := proto.LinkCleanName(name)
		if !ok {
			return c, errors.New("-name must hold some visible characters")
		}
		c.Name = clean
	}
	if opt.MaxPlayers != 0 || c.MaxPlayers == 0 {
		mp := opt.MaxPlayers
		if mp == 0 {
			mp = proto.LinkDefaultPlayers
		}
		c.MaxPlayers = mp
	}
	if c.MaxPlayers < 1 || c.MaxPlayers > proto.LinkMaxPlayers {
		return c, fmt.Errorf("-max-players must be 1..%d", proto.LinkMaxPlayers)
	}
	if c.DayLen < proto.LinkDayLenMin || c.DayLen > proto.LinkDayLenMax {
		return c, fmt.Errorf("-daylen must be %d..%d seconds", proto.LinkDayLenMin, proto.LinkDayLenMax)
	}
	return c, writeJSON(path, c, 0o644)
}

// readPasswordLine reads the first line of r, trimmed.
func readPasswordLine(r io.Reader) (string, error) {
	br := bufio.NewReader(io.LimitReader(r, 4096))
	line, err := br.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return linkauth.Clean(line), nil
}

// writeVerifier stores a new verifier for a password in auth.json.
func writeVerifier(dir, password string, now time.Time) (linkauth.Verifier, error) {
	v, err := linkauth.NewVerifier(password)
	if err != nil {
		return v, err
	}
	return v, writeJSON(filepath.Join(dir, authFile), authRecord{Verifier: v, SetAt: now.UTC()}, 0o600)
}

func readVerifier(dir string) (linkauth.Verifier, bool, error) {
	var a authRecord
	ok, err := readJSON(filepath.Join(dir, authFile), &a)
	if err != nil || !ok {
		return linkauth.Verifier{}, ok, err
	}
	if !a.Valid() {
		return linkauth.Verifier{}, false, fmt.Errorf("%s is damaged; set the password again with -set-password", filepath.Join(dir, authFile))
	}
	return a.Verifier, true, nil
}

// setupPassword makes sure auth.json holds a verifier (MP.6). generated is the
// password when this start made one up (print it once).
func setupPassword(dir, pwFile string, now time.Time, logf func(string, ...any)) (v linkauth.Verifier, generated string, err error) {
	if pwFile != "" {
		f, err := os.Open(pwFile)
		if err != nil {
			return v, "", fmt.Errorf("-password-file: %w", err)
		}
		pw, err := readPasswordLine(f)
		f.Close()
		if err != nil {
			return v, "", fmt.Errorf("-password-file: %w", err)
		}
		if err := linkauth.CheckPassword(pw); err != nil {
			return v, "", fmt.Errorf("-password-file: the password must be %d to %d characters", linkauth.MinPassword, linkauth.MaxPassword)
		}
		cur, ok, _ := readVerifier(dir)
		if ok && cur.Matches(pw) {
			return cur, "", nil
		}
		v, err := writeVerifier(dir, pw, now)
		if err == nil {
			_ = os.Remove(filepath.Join(dir, passwordFile))
			logf("password set from %s", pwFile)
		}
		return v, "", err
	}
	cur, ok, err := readVerifier(dir)
	if err != nil {
		return v, "", err
	}
	if ok {
		return cur, "", nil
	}
	pw, err := linkauth.GeneratePassword()
	if err != nil {
		return v, "", err
	}
	if err := writeAtomic(filepath.Join(dir, passwordFile), []byte(pw+"\n"), 0o600); err != nil {
		return v, "", err
	}
	v, err = writeVerifier(dir, pw, now)
	if err != nil {
		return v, "", err
	}
	logf("generated a password (kept in %s until you set your own with -set-password)", filepath.Join(dir, passwordFile))
	return v, pw, nil
}

// SetPassword is `wildcall -server -set-password`: it reads one line from in, stores
// a new verifier in the state dir's auth.json, removes password.txt and prints
// "Password set." to out. A running server picks it up at its next hello.
func SetPassword(stateDir string, in io.Reader, out io.Writer) error {
	if stateDir == "" {
		d, err := DefaultStateDir()
		if err != nil {
			return err
		}
		stateDir = d
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	pw, err := readPasswordLine(in)
	if err != nil {
		return err
	}
	if err := linkauth.CheckPassword(pw); err != nil {
		return fmt.Errorf("the password must be %d to %d characters", linkauth.MinPassword, linkauth.MaxPassword)
	}
	if _, err := writeVerifier(stateDir, pw, time.Now()); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(stateDir, passwordFile))
	fmt.Fprintln(out, "Password set.")
	return nil
}

// authStamp identifies the auth.json on disk (a running server reloads it when this
// changes).
type authStamp struct {
	mod  time.Time
	size int64
}

func statAuth(dir string) authStamp {
	fi, err := os.Stat(filepath.Join(dir, authFile))
	if err != nil {
		return authStamp{}
	}
	return authStamp{fi.ModTime(), fi.Size()}
}
