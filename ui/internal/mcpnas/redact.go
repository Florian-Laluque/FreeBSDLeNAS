package mcpnas

import "strings"

const redacted = "***"

// redactSecrets masque les champs sensibles connus de la configuration et des
// réponses d'administration. Le MCP ne doit jamais exposer un hash ou un secret.
func redactSecrets(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if isSecretKey(k) {
				x[k] = redacted
				continue
			}
			x[k] = redactSecrets(val)
		}
	case []any:
		for i := range x {
			x[i] = redactSecrets(x[i])
		}
	}
	return v
}

func isSecretKey(key string) bool {
	switch strings.ToLower(key) {
	case "admin_password_hash", "password_hash", "password",
		"secret", "secret_key", "token", "rpc_secret",
		"admin_token", "metrics_token":
		return true
	default:
		return false
	}
}
