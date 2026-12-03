package pin

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	prefix       = "fbpin1."
	maxTokenSize = 4096
)

var errLogin = errors.New("invalid protected login")

// Key is the in-memory key for the saved login. Its zero value is unusable.
type Key struct {
	secret [32]byte
}

func (Key) Format(s fmt.State, _ rune) { _, _ = s.Write([]byte("[private]")) }

func (Key) MarshalJSON() ([]byte, error) {
	return nil, errors.New("login keys cannot be serialized")
}

func (k Key) aead() (cipher.AEAD, error) {
	if k == (Key{}) {
		return nil, errLogin
	}
	block, err := aes.NewCipher(k.secret[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// IsSealed identifies the envelope, including a damaged payload. Only Open
// authenticates the contents.
func IsSealed(value string) bool { return strings.HasPrefix(value, prefix) }

func validToken(token string) bool {
	if len(token) == 0 || len(token) > maxTokenSize {
		return false
	}
	for i := range len(token) {
		if token[i] < '!' || token[i] > '~' {
			return false
		}
	}
	return true
}

func (k Key) Seal(token string) (string, error) {
	if !validToken(token) || IsSealed(token) {
		return "", errLogin
	}
	aead, err := k.aead()
	if err != nil {
		return "", err
	}
	raw := []byte(token)
	defer clear(raw)
	data := aead.Seal(nil, nil, raw, []byte(prefix))
	return prefix + base64.RawStdEncoding.EncodeToString(data), nil
}

func (k Key) Open(wrapped string) (string, error) {
	payload, ok := strings.CutPrefix(wrapped, prefix)
	if !ok {
		return "", errLogin
	}
	aead, err := k.aead()
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding.Strict()
	if len(payload) > enc.EncodedLen(maxTokenSize+aead.Overhead()) || strings.ContainsAny(payload, "\r\n") {
		return "", errLogin
	}
	data, err := enc.DecodeString(payload)
	if err != nil {
		return "", errLogin
	}
	raw, err := aead.Open(nil, nil, data, []byte(prefix))
	if err != nil {
		return "", errLogin
	}
	defer clear(raw)
	token := string(raw)
	if !validToken(token) || IsSealed(token) {
		return "", errLogin
	}
	return token, nil
}
