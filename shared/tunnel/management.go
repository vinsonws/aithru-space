package tunnel

import "time"

// Management uses a separate short-lived stream on an authenticated session.
type Command struct {
	Action    string `json:"action"`
	Operation string `json:"operationId,omitempty"`
	Target    string `json:"targetOperationId,omitempty"`
	Binding   string `json:"binding,omitempty"`
	LocalOrg  string `json:"localOrg,omitempty"`
	Expected  *int64 `json:"expectedVersion,omitempty"`
	Payload   struct {
		Digest  string     `json:"codeDigest,omitempty"`
		Expires *time.Time `json:"expiresAt,omitempty"`
		Limit   *int64     `json:"maxUses,omitempty"`
		Grant   string     `json:"authorizationId,omitempty"`
		Offset  int        `json:"offset,omitempty"`
	} `json:"payload"`
}

func (m Command) Valid() bool {
	switch m.Action {
	case "invitation.get", "authorization.list":
		return m.Payload.Offset >= 0
	case "operation.get", "operation.cancel":
		return ValidID.MatchString(m.Target)
	case "authorization.revoke":
		return ValidID.MatchString(m.Operation) && ValidID.MatchString(m.Payload.Grant)
	case "invitation.create", "invitation.reset", "invitation.stop":
		return ValidID.MatchString(m.Operation) && m.Expected != nil
	}
	return false
}
