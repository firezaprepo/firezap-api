// Package seal encrypts the secrets the server keeps in the database (the Meta access token and
// app secret of Cloud API mode), so that a copy of the database alone, such as a leaked backup,
// does not hand them over. The key comes from FZ_DATA_KEY in the environment, never from the
// database.
//
// A sealed value is text: "fzenc:v1:" followed by base64 of a 12-byte nonce and the AES-256-GCM
// ciphertext. Each value is bound to where it is stored (for example "fz_cloud/<instance>/
// access_token"), so a sealed value copied to another row or column does not open.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Prefix marks a sealed value. Meta tokens and app secrets never start with it, so a value
// without it is one stored before encryption was turned on.
const Prefix = "fzenc:v1:"

// MinKeyLength is the shortest FZ_DATA_KEY accepted.
const MinKeyLength = 32

// ErrOpen is a sealed value that none of the keys opens: a different FZ_DATA_KEY, or a damaged
// value.
var ErrOpen = errors.New("cannot decrypt: FZ_DATA_KEY is not the key it was encrypted with")

// Box seals with the current key and opens with the current key or an older one.
type Box struct {
	keys []cipher.AEAD // keys[0] is the current key
}

// New makes a Box from FZ_DATA_KEY and, optionally, the previous key (FZ_DATA_KEY_OLD) during a
// key change. Empty older keys are ignored.
func New(current string, older ...string) (*Box, error) {
	b := &Box{}
	for i, k := range append([]string{current}, older...) {
		if k == "" && i > 0 {
			continue
		}
		if len(k) < MinKeyLength {
			return nil, fmt.Errorf("a data key must have at least %d characters", MinKeyLength)
		}
		key, err := hkdf.Key(sha256.New, []byte(k), nil, "firezap-api data key v1", 32)
		if err != nil {
			return nil, err
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		b.keys = append(b.keys, aead)
	}
	return b, nil
}

// IsSealed reports whether a stored value is sealed.
func IsSealed(v string) bool { return strings.HasPrefix(v, Prefix) }

// Seal encrypts plain with the current key, bound to where it is stored. An empty value stays
// empty.
func (b *Box) Seal(plain, where string) (string, error) {
	if plain == "" {
		return "", nil
	}
	aead := b.keys[0]
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := aead.Seal(nonce, nonce, []byte(plain), []byte(where))
	return Prefix + base64.RawStdEncoding.EncodeToString(out), nil
}

// Open decrypts a stored value. A value that is not sealed is returned as it is. stale is true
// when the value should be written again with the current key: it was not sealed, or an older
// key opened it.
func (b *Box) Open(stored, where string) (plain string, stale bool, err error) {
	if !IsSealed(stored) {
		return stored, stored != "", nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(stored[len(Prefix):])
	if err != nil {
		return "", false, ErrOpen
	}
	for i, aead := range b.keys {
		n := aead.NonceSize()
		if len(raw) < n+aead.Overhead() {
			return "", false, ErrOpen
		}
		out, err := aead.Open(nil, raw[:n], raw[n:], []byte(where))
		if err == nil {
			return string(out), i > 0, nil
		}
	}
	return "", false, ErrOpen
}
