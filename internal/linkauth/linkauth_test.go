package linkauth

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// vectorInputs are the fixed inputs of the test vector in docs/contract.md
// ("Multiplayer", Authentication). Cross-checked with Python's hashlib/hmac.
func vectorInputs() (salt, nonce, clientNonce []byte) {
	salt = []byte("wildcall-salt-16")
	nonce = make([]byte, NonceLen)
	clientNonce = make([]byte, NonceLen)
	for i := range nonce {
		nonce[i] = byte(i)              // 00 01 02 … 1f
		clientNonce[i] = byte(0xff - i) // ff fe fd … e0
	}
	return
}

const (
	vectorPassword = "  wren-oak-47  " // Clean → "wren-oak-47"
	vectorKey      = "fdde13fe84a491ae54ff4aa38468b461ef090d24dfe5f68d067479840d60c855"
	vectorMAC      = "b6748f6cf1ec5b40080c0a7db61af74affb3edda29a6eaefb265f4688daa83cb"
	vectorProof    = "1536e7b79a48a3ed77fc260ef20dfda3bbfd0fe40d22c5519ae6ec205c8a9c62"
)

func TestFixedVector(t *testing.T) {
	salt, nonce, cn := vectorInputs()
	key, err := Derive(vectorPassword, salt, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(key); got != vectorKey {
		t.Fatalf("key %s, want %s", got, vectorKey)
	}
	mac := MAC(key, nonce, cn)
	if got := hex.EncodeToString(mac); got != vectorMAC {
		t.Fatalf("mac %s, want %s", got, vectorMAC)
	}
	if got := hex.EncodeToString(Proof(key, nonce, cn)); got != vectorProof {
		t.Fatalf("proof %s, want %s", got, vectorProof)
	}
	if !Verify(key, nonce, cn, unhex(t, vectorMAC)) {
		t.Fatal("Verify rejected the vector's MAC")
	}
	if !VerifyProof(key, nonce, cn, unhex(t, vectorProof)) {
		t.Fatal("VerifyProof rejected the vector's proof")
	}
}

// The PBKDF2 underneath is the standard one (RFC 7914 §11-style vectors for
// PBKDF2-HMAC-SHA256, P="password", S="salt").
func TestPBKDF2KnownAnswers(t *testing.T) {
	for _, c := range []struct {
		iter int
		want string
	}{
		{1, "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"},
		{2, "ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43"},
	} {
		k, err := derive("password", []byte("salt"), c.iter, 32)
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(k); got != c.want {
			t.Errorf("iter %d: %s, want %s", c.iter, got, c.want)
		}
	}
}

func TestVerifyRejects(t *testing.T) {
	salt, nonce, cn := vectorInputs()
	key := unhex(t, vectorKey)
	mac := unhex(t, vectorMAC)
	bad := func(name string, k, n, c, m []byte) {
		t.Helper()
		if Verify(k, n, c, m) {
			t.Errorf("%s: accepted", name)
		}
	}
	flip := func(b []byte, i int) []byte {
		out := append([]byte(nil), b...)
		out[i] ^= 1
		return out
	}
	bad("mac bit", key, nonce, cn, flip(mac, 31))
	bad("nonce bit", key, flip(nonce, 0), cn, mac)
	bad("client nonce bit", key, nonce, flip(cn, 5), mac)
	bad("swapped nonces", key, cn, nonce, mac)
	bad("short mac", key, nonce, cn, mac[:31])
	bad("short nonce", key, nonce[:16], cn, mac)
	bad("empty", key, nil, nil, nil)
	other, err := Derive("wren-oak-48", salt, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	bad("other password", other, nonce, cn, mac)
	// The proof is not a MAC (labelled), so a server cannot be fooled by echoing.
	if bytes.Equal(Proof(key, nonce, cn), MAC(key, nonce, cn)) {
		t.Error("proof equals mac")
	}
	if VerifyProof(key, nonce, cn, mac) {
		t.Error("VerifyProof accepted a MAC")
	}
}

func TestParamsAndPasswords(t *testing.T) {
	salt, _, _ := vectorInputs()
	for _, p := range []Params{
		{Alg: "scrypt", Iter: DefaultIter, Len: KeyLen},
		{Alg: AlgPBKDF2SHA256, Iter: MinIter - 1, Len: KeyLen},
		{Alg: AlgPBKDF2SHA256, Iter: MaxIter + 1, Len: KeyLen},
		{Alg: AlgPBKDF2SHA256, Iter: DefaultIter, Len: 16},
	} {
		if _, err := Derive("wren-oak-47", salt, p); err == nil {
			t.Errorf("Derive accepted %+v", p)
		}
	}
	if _, err := Derive("wren-oak-47", salt[:8], DefaultParams()); err == nil {
		t.Error("short salt accepted")
	}
	for _, pw := range []string{"", "   ", "abc", strings.Repeat("x", MaxPassword+1)} {
		if CheckPassword(pw) == nil {
			t.Errorf("password %q accepted", pw)
		}
	}
	if CheckPassword(" abcd ") != nil {
		t.Error("4-character password refused")
	}
}

func TestVerifierRoundTrip(t *testing.T) {
	v, err := NewVerifier("k7mq-x3tp-9rwd")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var back Verifier
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !back.Valid() || !back.Matches(" k7mq-x3tp-9rwd") || back.Matches("k7mq-x3tp-9rwe") {
		t.Fatalf("verifier round trip broken: %s", b)
	}
	nonce, _ := NewNonce()
	cn, _ := NewNonce()
	key, err := Derive("k7mq-x3tp-9rwd", back.Salt, back.KDF)
	if err != nil {
		t.Fatal(err)
	}
	if !back.Check(nonce, cn, MAC(key, nonce, cn)) {
		t.Fatal("Check refused the right MAC")
	}
	if (Verifier{}).Check(nonce, cn, MAC(key, nonce, cn)) {
		t.Fatal("an empty verifier accepted a MAC")
	}
}

func TestGeneratePassword(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		pw, err := GeneratePassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(pw) != 14 || pw[4] != '-' || pw[9] != '-' || CheckPassword(pw) != nil {
			t.Fatalf("bad password %q", pw)
		}
		for _, c := range strings.ReplaceAll(pw, "-", "") {
			if !strings.ContainsRune(passwordAlphabet, c) {
				t.Fatalf("password %q has %q", pw, c)
			}
		}
		if seen[pw] {
			t.Fatalf("repeated password %q", pw)
		}
		seen[pw] = true
	}
}
