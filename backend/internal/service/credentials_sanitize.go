package service

import "github.com/Wei-Shaw/sub2api/internal/domain"

// SanitizeStoredCredentials strips secrets that must never be persisted on the
// account credentials map after conversion to OAuth tokens (Grok Web SSO / password).
// Call from admin create/update/import/apply-oauth paths.
//
// Cookie is stripped for every platform except doubao: the doubao session cookie
// IS the account credential (QR login has no OAuth token to convert to), so
// deleting it would make the account unusable. sessionid/sid_tt are kept too.
// The platform argument selects that exception.
func SanitizeStoredCredentials(platform string, creds map[string]any) map[string]any {
	if creds == nil {
		return nil
	}
	keys := []string{"password", "sso_token", "sso", "sso-rw", "clearTextPassword"}
	if platform != domain.PlatformDoubao {
		keys = append(keys, "cookie")
	}
	for _, key := range keys {
		delete(creds, key)
	}
	return creds
}
