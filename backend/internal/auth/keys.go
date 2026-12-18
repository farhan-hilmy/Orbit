package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"
)

// API keys look like  orb_<keyid>_<secret>.
// The key id is public and used for lookup; the whole key is hashed with
// SHA-256 (fine for 256-bit random secrets) and only the hash is stored.
const APIKeyPrefix = "orb_"

const keyIDAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

type GeneratedKey struct {
	Key   string // shown to the user exactly once
	KeyID string
	Hash  []byte
	Hint  string
}

func GenerateAPIKey() GeneratedKey {
	id := make([]byte, 12)
	rnd := make([]byte, 12)
	_, _ = rand.Read(rnd)
	for i := range id {
		id[i] = keyIDAlphabet[int(rnd[i])%len(keyIDAlphabet)]
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	key := APIKeyPrefix + string(id) + "_" + base64.RawURLEncoding.EncodeToString(secret)
	return GeneratedKey{Key: key, KeyID: string(id), Hash: HashToken(key), Hint: key[len(key)-4:]}
}

// ParseAPIKey extracts the key id from a presented key.
func ParseAPIKey(key string) (keyID string, ok bool) {
	if !strings.HasPrefix(key, APIKeyPrefix) || len(key) > 200 {
		return "", false
	}
	rest := key[len(APIKeyPrefix):]
	id, secret, found := strings.Cut(rest, "_")
	if !found || len(id) != 12 || len(secret) < 20 {
		return "", false
	}
	return id, true
}

func HashToken(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func EqualHash(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// RandomToken returns a URL-safe random token with n bytes of entropy.
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
