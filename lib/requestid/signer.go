package requestid

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

const tokenLifetime = 2 * time.Minute

type Signer struct {
	key []byte
}

// NewSigner accepts an optional hex-encoded shared key for replicated
// interceptors. A single interceptor can use an ephemeral random key.
func NewSigner(encodedKey string) (*Signer, error) {
	key := make([]byte, 32)
	if encodedKey == "" {
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	} else {
		decoded, err := hex.DecodeString(encodedKey)
		if err != nil || len(decoded) != len(key) {
			return nil, errors.New("request ID signing key must contain 32 hex-encoded bytes")
		}
		copy(key, decoded)
	}
	return &Signer{key: key}, nil
}

func (s *Signer) Sign(id string, now time.Time) string {
	payload := id + "." + strconv.FormatInt(now.Add(tokenLifetime).Unix(), 10)
	return payload + "." + hex.EncodeToString(s.digest(payload))
}

func (s *Signer) Verify(token string, now time.Time) string {
	if len(token) > 128 {
		return ""
	}
	payload, signature, found := strings.Cut(token, ".")
	if !found {
		return ""
	}
	expiration, signature, found := strings.Cut(signature, ".")
	if !found || !Valid(payload) {
		return ""
	}
	expires, err := strconv.ParseInt(expiration, 10, 64)
	if err != nil || expires <= now.Unix() || expires > now.Add(tokenLifetime).Unix() {
		return ""
	}
	actual, err := hex.DecodeString(signature)
	if err != nil || !hmac.Equal(actual, s.digest(payload+"."+expiration)) {
		return ""
	}
	return payload
}

func (s *Signer) digest(payload string) []byte {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(payload))
	return mac.Sum(nil)
}
