package protocol

import (
	"encoding/json"
	"strings"
)

// Redact removes credential values from model replies and watch events. Prepared
// plans travel only to the requesting user's client and are never printed.
func Redact(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	var clean func(any)
	clean = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				switch strings.ToLower(k) {
				case "psk", "pin", "password", "passphrase":
					delete(x, k)
				default:
					clean(child)
				}
			}
		case []any:
			for _, child := range x {
				clean(child)
			}
		}
	}
	clean(value)
	b, _ := json.Marshal(value)
	return b
}

func RedactResponse(r Response) Response {
	r.Desired = Redact(r.Desired)
	r.Observed = Redact(r.Observed)
	return r
}
