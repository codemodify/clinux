package daemon

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"github.com/codemodify/codalinux/core/system-config/internal/rpc"
)

// Exercise the wire path: handler-only tests would miss a forgotten redaction
// in either replies or the watch transport.
func TestSecretsOnWireAndConcurrentEditCompletion(t *testing.T) {
	s := New(Options{Socket: t.TempDir() + "/model.sock", Scan: func(string) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}})
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	go s.Serve()
	c, err := rpc.Dial(s.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	call := func(req protocol.Request) protocol.Response {
		t.Helper()
		response, err := c.Call(req)
		if err != nil || !response.OK {
			t.Fatalf("request %s: %v %+v", req.Op, err, response)
		}
		return response
	}
	set := func(secret string) protocol.Response {
		data, _ := json.Marshal(map[string]any{"wifi": map[string]string{"device": "wlan0", "connect": "Cafe", "psk": secret}})
		return call(protocol.Request{Op: protocol.OpSet, Path: "network", Data: data})
	}
	oldSecret, newSecret := "first-secret-password", "second-secret-password"
	responses := []protocol.Response{set(oldSecret)}
	for _, op := range []string{protocol.OpGet, protocol.OpWatch} {
		responses = append(responses, call(protocol.Request{Op: op, Path: "network"}))
	}
	for _, response := range responses {
		wire, _ := json.Marshal(response)
		if strings.Contains(string(wire), oldSecret) {
			t.Fatal("model reply exposed a credential")
		}
	}
	prepared := call(protocol.Request{Op: protocol.OpApply, Path: "network"})
	if prepared.Plan == nil || len(prepared.Plan.Ops) != 1 || prepared.Plan.Ops[0].PSK != oldSecret {
		t.Fatal("original client did not receive the secret required by its prepared plan")
	}
	set(newSecret)
	completed, _ := json.Marshal(map[string]string{"id": prepared.Plan.ID})
	call(protocol.Request{Op: protocol.OpApplied, Path: "network", Data: completed})
	newPlan := call(protocol.Request{Op: protocol.OpApply, Path: "network"})
	if newPlan.Plan == nil || newPlan.Plan.Ops[0].PSK != newSecret {
		t.Fatal("old completion cleared a newer edit")
	}
	completed, _ = json.Marshal(map[string]string{"id": newPlan.Plan.ID})
	call(protocol.Request{Op: protocol.OpApplied, Path: "network", Data: completed})
	remaining, _, _ := s.st.Get("network")
	if strings.Contains(string(remaining), newSecret) {
		t.Fatal("completed credential remained in model")
	}
}
