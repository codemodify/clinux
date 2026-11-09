package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestModelResponsesRemoveNestedSecrets(t *testing.T) {
	raw := json.RawMessage(`{"wifi":{"psk":"wirelesssecret","connect":"Cafe"},"devices":[{"pin":"123456"}]}`)
	r := RedactResponse(Response{OK: true, Desired: raw, Observed: raw})
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "wirelesssecret") || strings.Contains(string(b), "123456") {
		t.Fatalf("secret leaked: %s", b)
	}
	if !strings.Contains(string(b), "Cafe") {
		t.Fatal("non-secret state lost")
	}
}
