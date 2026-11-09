package applyd

import (
	"context"
	"fmt"
	"github.com/codemodify/codalinux/core/system-config/internal/applyexec"
	"github.com/codemodify/codalinux/core/system-config/internal/peercred"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"github.com/codemodify/codalinux/core/system-config/internal/rpc"
	"github.com/codemodify/codalinux/core/system-config/internal/sockpath"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const Action = "org.codalinux.system-config.modify"

type Server struct {
	Socket    string
	Runner    *applyexec.Runner
	Authorize func(peercred.Credentials, protocol.Plan) error
	rpc       *rpc.Server
	mu        sync.Mutex
}

func New(socket string) *Server {
	if socket == "" {
		socket = sockpath.Apply()
	}
	s := &Server{Socket: socket, Runner: applyexec.New(), Authorize: authorizePolkit}
	s.rpc = &rpc.Server{Socket: socket, HandlePeer: s.handle, PrepareSocket: prepareSystemSocket,
		SocketMode: 0o666, MaxConnections: 16, MaxRequestBytes: 1 << 20, ReadTimeout: 15 * time.Second}
	return s
}

func prepareSystemSocket(socket string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("privileged settings service must run as root")
	}
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid privileged socket directory")
	}
	if err := checkRootDirectory(dir); err != nil {
		return err
	}
	return os.Chmod(dir, 0o755)
}

func (s *Server) Listen() error { return s.rpc.Listen() }
func (s *Server) Serve() error  { return s.rpc.Serve() }
func (s *Server) Close() error  { return s.rpc.Close() }

func (s *Server) handle(peer peercred.Credentials, req protocol.Request) protocol.Response {
	if req.Op != protocol.OpExec || req.Plan == nil || len(req.Plan.Ops) == 0 {
		return protocol.Response{OK: false, Error: "exec requires a nonempty typed plan"}
	}
	pl := *req.Plan
	if err := applyexec.ValidatePlan(pl); err != nil {
		return protocol.Response{OK: false, Error: err.Error()}
	}
	for _, op := range pl.Ops {
		if protocol.SessionOp(op.Type) {
			return protocol.Response{OK: false, Error: "session settings must run as the invoking user"}
		}
	}
	if s.Authorize == nil {
		return protocol.Response{OK: false, Error: "authorization unavailable"}
	}
	if err := s.Authorize(peer, pl); err != nil {
		return protocol.Response{OK: false, Error: err.Error()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Runner.Exec(pl); err != nil {
		msg := err.Error()
		for _, op := range pl.Ops {
			for _, secret := range []string{op.PSK, op.PIN} {
				if secret != "" {
					msg = strings.ReplaceAll(msg, secret, "[redacted]")
				}
			}
		}
		return protocol.Response{OK: false, Error: msg}
	}
	return protocol.Response{OK: true}
}

func authorizePolkit(peer peercred.Credentials, p protocol.Plan) error {
	if peer.UID == 0 {
		return nil
	}
	if peer.UID < 0 || peer.PID <= 0 {
		return fmt.Errorf("invalid caller credentials")
	}
	start, err := peercred.StartTime(peer.PID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var ops []string
	for _, op := range p.Ops {
		ops = append(ops, op.Type)
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/pkcheck", "--action-id", Action,
		"--process", fmt.Sprintf("%d,%s,%d", peer.PID, start, peer.UID),
		"--allow-user-interaction", "--detail", "operations", strings.Join(ops, ","))
	cmd.Env = []string{"PATH=/usr/bin", "LANG=C.UTF-8"}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("not authorized; authenticate as an administrator using a console or desktop authentication agent")
	}
	return nil
}
