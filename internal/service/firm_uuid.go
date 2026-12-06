package service

import "uuid"

// canonicalizeUUID parses s and returns it in canonical lowercase form, so that
// "3F1C9A2E-..." and "3f1c9a2e-..." refer to the same firm. Shared by the firm and payment use cases.
func canonicalizeUUID(s string) (string, bool) {
	u, err := uuid.Parse(s)
	if err != nil {
		return "", false
	}
	return u.String(), true
}
