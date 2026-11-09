package applyd

import (
	"errors"
	"github.com/codemodify/codalinux/core/system-config/internal/peercred"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthorizationUsesEachCallerAndDenialDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "locale.conf")
	if err := os.WriteFile(file, []byte("LANG=C\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(filepath.Join(dir, "unused.sock"))
	s.Runner.LocaleConf = file
	s.Runner.Run = func(string, ...string) (string, error) { return "", nil }
	// A denied operation must leave a real configuration fixture unchanged.
	s.Runner.WriteFile = func(path string, data []byte, mode os.FileMode) error {
		return os.WriteFile(path, data, mode)
	}
	var peers []peercred.Credentials
	s.Authorize = func(p peercred.Credentials, _ protocol.Plan) error {
		peers = append(peers, p)
		if p.UID != 1001 {
			return errors.New("denied")
		}
		return nil
	}
	req := protocol.Request{Op: protocol.OpExec, Plan: &protocol.Plan{Ops: []protocol.PlanOp{{Type: protocol.OpLocaleLang, Value: "en_US.UTF-8"}}}}
	denied := peercred.Credentials{PID: 71, UID: 1002, GID: 1002}
	if r := s.handle(denied, req); r.OK {
		t.Fatal("unauthorized change accepted")
	}
	b, _ := os.ReadFile(file)
	if string(b) != "LANG=C\n" {
		t.Fatal("denied request changed config")
	}
	allowed := peercred.Credentials{PID: 83, UID: 1001, GID: 1200}
	if r := s.handle(allowed, req); !r.OK {
		t.Fatal(r.Error)
	}
	b, _ = os.ReadFile(file)
	if string(b) != "LANG=en_US.UTF-8\n" {
		t.Fatal("authorized request not applied")
	}
	if len(peers) != 2 || peers[0] != denied || peers[1] != allowed {
		t.Fatalf("caller identity lost: %+v", peers)
	}
	// The prior user's authorization is not reused for a different user/request.
	if r := s.handle(denied, req); r.OK {
		t.Fatal("authorization cached across callers")
	}
}

func TestInvalidTailRejectedBeforeAuthorizationOrExecution(t *testing.T) {
	s := New("")
	s.Authorize = func(peercred.Credentials, protocol.Plan) error {
		t.Fatal("invalid plan reached authorization")
		return nil
	}
	s.Runner.Run = func(string, ...string) (string, error) { t.Fatal("invalid plan executed"); return "", nil }
	p := protocol.Plan{Ops: []protocol.PlanOp{{Type: protocol.OpLocaleLang, Value: "C"}, {Type: protocol.OpUserShell, Name: "root;bad", Value: "/bin/bash"}}}
	if r := s.handle(peercred.Credentials{UID: 1001}, protocol.Request{Op: protocol.OpExec, Plan: &p}); r.OK {
		t.Fatal("invalid tail accepted")
	}
}

func TestRootExecutorRefusesUserSessionPlans(t *testing.T) {
	s := New("")
	s.Authorize = func(peercred.Credentials, protocol.Plan) error {
		t.Fatal("session operation reached root auth")
		return nil
	}
	p := protocol.Plan{Ops: []protocol.PlanOp{{Type: protocol.OpDisplayScale, Output: "eDP-1", Scale: 2}}}
	if r := s.handle(peercred.Credentials{UID: 1001}, protocol.Request{Op: protocol.OpExec, Plan: &p}); r.OK {
		t.Fatal("root user-session write accepted")
	}
}
