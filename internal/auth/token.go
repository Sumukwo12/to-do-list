package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// ErrInvalidToken is returned when a bearer token cannot be trusted or has expired.
var ErrInvalidToken = errors.New("invalid or expired token")

// Authenticator signs and verifies compact bearer tokens for API requests.
type Authenticator struct {
	secret []byte
	ttl    time.Duration
}

// claims is the JSON payload embedded in each signed token.
type claims struct {
	UserID string `json:"sub"`
	Exp    int64  `json:"exp"`
}

// NewAuthenticator creates a token helper with the shared signing secret and expiry.
func NewAuthenticator(secret []byte, ttl time.Duration) Authenticator {
	return Authenticator{secret: secret, ttl: ttl}
}

// Generate creates a signed token containing the user id and expiration time.
func (a Authenticator) Generate(userID string) (string, error) {
	payload, err := json.Marshal(claims{
		UserID: userID,
		Exp:    time.Now().Add(a.ttl).Unix(),
	})
	if err != nil {
		return "", err
	}

	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	signature := a.sign(encodedPayload)
	return encodedPayload + "." + signature, nil
}

// Verify checks a token signature and expiry, then returns the authenticated user id.
func (a Authenticator) Verify(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", ErrInvalidToken
	}

	// Use constant-time comparison so invalid signatures do not leak timing clues.
	expected := a.sign(parts[0])
	if subtle.ConstantTimeCompare([]byte(expected), []byte(parts[1])) != 1 {
		return "", ErrInvalidToken
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", ErrInvalidToken
	}

	var c claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return "", ErrInvalidToken
	}
	if c.UserID == "" || time.Now().Unix() > c.Exp {
		return "", ErrInvalidToken
	}
	return c.UserID, nil
}

// sign returns the HMAC-SHA256 signature for an already encoded payload.
func (a Authenticator) sign(payload string) string {
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
