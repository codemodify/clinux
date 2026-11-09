// Command system-config-apply authenticates clients and executes typed machine plans.
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/codemodify/codalinux/core/system-config/internal/applyd"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"github.com/codemodify/codalinux/core/system-config/internal/sockpath"
)

func main() {
	if os.Geteuid() != 0 {
		log.Fatal("system-config-apply requires root; use system-config from your own account")
	}
	sock := flag.String("socket", sockpath.Apply(), "listen socket")
	flag.Parse()

	s := applyd.New(*sock)
	if err := s.Listen(); err != nil {
		log.Fatal(err)
	}
	log.Printf("system-config-apply listening on %s with per-request polkit authorization; allowlist (%d): %s",
		*sock, len(protocol.ApplyOps), protocol.ApplyOpsLog())
	go func() {
		if err := s.Serve(); err != nil {
			log.Printf("serve: %v", err)
		}
	}()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	_ = s.Close()
}
