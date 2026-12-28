// Package credential defines registration data shared by Cloud and Gateway.
package credential

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

type Enrollment struct{ Org, Gateway, Code, CredentialID, SecretDigest string }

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
	Org, Gateway, ID, Secret, CandidateID, CandidateSecret, GrantDigest string
	Cancel                                                              bool
}
