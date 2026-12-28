// Package credential defines registration data shared by Cloud and Gateway.
package credential

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

// Enrollment selects the organization solely through the single-use grant.
// Current is required only when rotating an existing binding.
type Enrollment struct {
	Code, CredentialID, SecretDigest string
	Current                          *Proof `json:",omitempty"`
}

type Proof struct{ ID, Secret, Binding string }
type Preview struct {
	Org, Binding, Purpose, ReplacesID string
	ExpiresAt                         time.Time
}

type Registration struct{ Org, Binding, CredentialID string }

func Token() (string, []byte) {
	b := make([]byte, 32)
	rand.Read(b)
	h := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(b), h[:]
}

func Digest(token string) []byte {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 32 {
		return nil
	}
	h := sha256.Sum256(b)
	return h[:]
}

// RotationCheck is only accepted on the HTTPS device endpoint.
type RotationCheck struct {
	Binding, ID, Secret, CandidateID, CandidateSecret, GrantDigest string
	Cancel                                                         bool
}
