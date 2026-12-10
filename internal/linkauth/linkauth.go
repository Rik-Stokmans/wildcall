// Package linkauth is the password check of the link between a linked local engine
// and the world server (docs/contract.md "Multiplayer"). It is a challenge-response,
// so the password never crosses the network:
//
//	server → client  challenge {nonce (32 random bytes), salt (16 bytes, per server), kdf params}
//	client           key = Derive(password, salt, params)       // PBKDF2-HMAC-SHA256
//	client → server  auth {clientNonce (32 random bytes), mac = MAC(key, nonce, clientNonce)}
//	server           Verify(key, nonce, clientNonce, mac)        // constant time
//	server → client  accepted {…, proof = Proof(key, nonce, clientNonce)}
//	client           VerifyProof(key, nonce, clientNonce, proof) // the server knew the password too
//
// MAC   = HMAC-SHA256(key, nonce || clientNonce)
// Proof = HMAC-SHA256(key, "wildcall-server" || nonce || clientNonce)
//
// The server keeps only a Verifier (salt, params, derived key) in its state dir, never
// the password itself. The derived key is password-equivalent for this protocol, so
// the file holding it is private (0600). Both the world server and the linked engine
// use this package, so they cannot disagree on a byte.
package linkauth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

const (
	// AlgPBKDF2SHA256 is the only key-derivation function: PBKDF2 with HMAC-SHA256.
	AlgPBKDF2SHA256 = "pbkdf2-sha256"
	// DefaultIter is the PBKDF2 iteration count a new server uses (~60-120 ms on a
	// laptop core: slow for a guesser, unnoticeable once per connection).
	DefaultIter = 200_000
	// MinIter / MaxIter bound what a client accepts from a challenge: a weaker
	// derivation is refused, and a hostile server cannot make the client spin.
	MinIter = 100_000
	MaxIter = 2_000_000
	// KeyLen is the derived key length in bytes.
	KeyLen = 32
	// SaltLen is the per-server salt length in bytes.
	SaltLen = 16
	// NonceLen is the length of the server's and the client's nonces in bytes.
	NonceLen = 32
	// MACLen is the length of a MAC and of a Proof (HMAC-SHA256).
	MACLen = sha256.Size
	// MinPassword / MaxPassword bound a password's length in bytes (after trimming).
	MinPassword = 4
	MaxPassword = 128
)

// proofLabel prefixes the server's proof so it can never equal a client MAC.
const proofLabel = "wildcall-server"

// Params are the key-derivation parameters a server announces in its challenge.
type Params struct {
	Alg  string `json:"alg"`  // AlgPBKDF2SHA256
	Iter int    `json:"iter"` // PBKDF2 iterations, MinIter..MaxIter
	Len  int    `json:"len"`  // derived key bytes, KeyLen
}

// DefaultParams are the parameters of a new server.
func DefaultParams() Params { return Params{Alg: AlgPBKDF2SHA256, Iter: DefaultIter, Len: KeyLen} }

// Validate reports whether a client may derive a key with these parameters.
func (p Params) Validate() error {
	if p.Alg != AlgPBKDF2SHA256 {
		return fmt.Errorf("linkauth: unknown key derivation %q", p.Alg)
	}
	if p.Iter < MinIter || p.Iter > MaxIter {
		return fmt.Errorf("linkauth: %d iterations is outside %d..%d", p.Iter, MinIter, MaxIter)
	}
	if p.Len != KeyLen {
		return fmt.Errorf("linkauth: key length %d, want %d", p.Len, KeyLen)
	}
	return nil
}

// ErrPassword is returned for a password that is empty, too short or too long.
var ErrPassword = errors.New("linkauth: the password must be 4 to 128 characters")

// Clean is the password as it is used: surrounding white space removed (a pasted
// password keeps working). Both sides clean before deriving.
func Clean(password string) string { return strings.TrimSpace(password) }

// CheckPassword reports whether a password (after Clean) is acceptable.
func CheckPassword(password string) error {
	n := len(Clean(password))
	if n < MinPassword || n > MaxPassword {
		return ErrPassword
	}
	return nil
}

// Derive is the shared key: PBKDF2-HMAC-SHA256(Clean(password), salt, p.Iter, p.Len).
func Derive(password string, salt []byte, p Params) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if err := CheckPassword(password); err != nil {
		return nil, err
	}
	if len(salt) != SaltLen {
		return nil, fmt.Errorf("linkauth: salt is %d bytes, want %d", len(salt), SaltLen)
	}
	return derive(Clean(password), salt, p.Iter, p.Len)
}

func derive(password string, salt []byte, iter, n int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, iter, n)
}

// MAC is the client's answer: HMAC-SHA256(key, nonce || clientNonce).
func MAC(key, nonce, clientNonce []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(nonce)
	m.Write(clientNonce)
	return m.Sum(nil)
}

// Verify checks a client's MAC in constant time. Nonces of the wrong length fail.
func Verify(key, nonce, clientNonce, mac []byte) bool {
	if len(nonce) != NonceLen || len(clientNonce) != NonceLen || len(mac) != MACLen || len(key) != KeyLen {
		return false
	}
	return hmac.Equal(MAC(key, nonce, clientNonce), mac)
}

// Proof is the server's answer in accepted: HMAC-SHA256(key, "wildcall-server" ||
// nonce || clientNonce). A client that checks it knows the server holds the password.
func Proof(key, nonce, clientNonce []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(proofLabel))
	m.Write(nonce)
	m.Write(clientNonce)
	return m.Sum(nil)
}

// VerifyProof checks the server's proof in constant time.
func VerifyProof(key, nonce, clientNonce, proof []byte) bool {
	if len(proof) != MACLen || len(key) != KeyLen {
		return false
	}
	return hmac.Equal(Proof(key, nonce, clientNonce), proof)
}

// Random returns n bytes from crypto/rand (nonces, salts).
func Random(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// NewNonce returns a fresh NonceLen-byte nonce.
func NewNonce() ([]byte, error) { return Random(NonceLen) }

// NewSalt returns a fresh SaltLen-byte salt.
func NewSalt() ([]byte, error) { return Random(SaltLen) }

// Verifier is what a server stores for its password (the state dir's auth.json).
// []byte fields are base64 (standard, padded) in JSON.
type Verifier struct {
	KDF  Params `json:"kdf"`
	Salt []byte `json:"salt"`
	Key  []byte `json:"key"`
}

// NewVerifier derives a verifier for a password with a fresh salt and DefaultParams.
func NewVerifier(password string) (Verifier, error) {
	salt, err := NewSalt()
	if err != nil {
		return Verifier{}, err
	}
	p := DefaultParams()
	key, err := Derive(password, salt, p)
	if err != nil {
		return Verifier{}, err
	}
	return Verifier{KDF: p, Salt: salt, Key: key}, nil
}

// Valid reports whether the verifier is usable.
func (v Verifier) Valid() bool {
	return v.KDF.Validate() == nil && len(v.Salt) == SaltLen && len(v.Key) == KeyLen
}

// Check verifies a client's MAC against this verifier (constant time).
func (v Verifier) Check(nonce, clientNonce, mac []byte) bool {
	return v.Valid() && Verify(v.Key, nonce, clientNonce, mac)
}

// Matches reports whether a password is the one this verifier was made from (used
// by -password-file to tell whether the stored verifier is current).
func (v Verifier) Matches(password string) bool {
	if !v.Valid() {
		return false
	}
	k, err := Derive(password, v.Salt, v.KDF)
	return err == nil && hmac.Equal(k, v.Key)
}

// passwordAlphabet has no look-alikes (no 0/o, 1/l/i).
const passwordAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// GeneratePassword returns a new random password of three groups of four, e.g.
// "k7mq-x3tp-9rwd" (about 59 bits): easy to read out to a friend.
func GeneratePassword() (string, error) {
	raw, err := Random(12)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i, c := range raw {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		// 256 % 31 != 0: the tiny bias is irrelevant for a 59-bit secret.
		b.WriteByte(passwordAlphabet[int(c)%len(passwordAlphabet)])
	}
	return b.String(), nil
}
