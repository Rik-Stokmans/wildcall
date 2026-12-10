package save

// Linked adventures (docs/contract.md "Multiplayer", MP.7). A player's progress on
// a world server is a separate adventure from their single-player one, kept on their
// own machine under the single-player save directory:
//
//	<save dir>/servers/<serverId>/<nameKey>/save.json (+ .bak, photos/)
//
// serverId is the server's fixed 16-hex id (from its challenge); nameKey is the
// first 16 hex characters of SHA-256 of the lower-cased, cleaned player name, so
// "Sam" and "sam" are one adventure and two friends on one computer are two.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Link is what a linked adventure's save remembers about its server.
type Link struct {
	ServerID   string `json:"serverId"`   // 16 lowercase hex: the server's state dir
	ServerName string `json:"serverName"` // as the server last called itself
	Addr       string `json:"addr"`       // host:port last used
	Name       string `json:"name"`       // the player's name as typed (cleaned)
	// AdventureKey identifies this adventure to the server (proto.LinkAuth): random
	// hex made with the adventure and sent on every connection, so a reconnect keeps
	// the player's id.
	AdventureKey string `json:"adventureKey"`
}

// ServersDir is the folder of a save directory that holds the linked adventures.
const ServersDir = "servers"

// ValidServerID reports whether a server id is safe to use as a folder name: exactly
// 16 lowercase hex characters. A server's id comes over the network: anything else
// (a path, "..") is refused before it reaches the file system.
func ValidServerID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// NameKey is the folder name of a player's adventure on a server: the first 16 hex
// characters of SHA-256 of the lower-cased name (clean the name first).
func NameKey(name string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(name))))
	return hex.EncodeToString(sum[:])[:16]
}

// LinkedDir is the save directory of the adventure of name on server serverID,
// under the single-player save directory root.
func LinkedDir(root, serverID, name string) (string, error) {
	if !ValidServerID(serverID) {
		return "", errors.New("save: bad server id")
	}
	if strings.TrimSpace(name) == "" {
		return "", errors.New("save: no player name")
	}
	return filepath.Join(root, ServersDir, serverID, NameKey(name)), nil
}

// NewAdventureKey makes a fresh adventure key: 32 random lowercase hex characters.
func NewAdventureKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand never fails (Go 1.24+: it would crash instead)
	return hex.EncodeToString(b[:])
}

// ReadLink reads only the Link of the save in dir (nil when there is no save, it
// cannot be read or it is not a linked adventure). It never moves anything aside.
func ReadLink(dir string) *Link {
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		return nil
	}
	var probe struct {
		Link *Link `json:"link"`
	}
	if json.Unmarshal(data, &probe) != nil {
		return nil
	}
	return probe.Link
}
