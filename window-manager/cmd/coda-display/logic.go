package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/codemodify/codalinux/window-manager/internal/apps"
	"github.com/codemodify/codalinux/window-manager/internal/link"
)

const (
	patience = 3 * time.Second // for an answer
	healthy  = 10 * time.Second
)

// logic is the program that decides where windows go. When it ends or hangs it is started
// again, and windows stay where they are meanwhile.
type logic struct {
	answers chan link.Answer
	ended   chan error
	timer   *time.Timer // for its next start, or for an answer that is late

	process  *os.Process
	reports  chan link.Report
	sent     uint32
	answered uint32
	begun    time.Time
	failures int
	waiting  bool // for its next start
	closing  bool
}

func newLogic() *logic {
	l := &logic{answers: make(chan link.Answer, 16), ended: make(chan error, 1), timer: time.NewTimer(time.Hour)}
	l.timer.Stop()
	return l
}

func (l *logic) start(desk *apps.Desk) {
	l.waiting, l.begun = false, time.Now()
	if err := l.launch(); err != nil {
		l.over(desk, err)
		return
	}
	desk.Attach(l.report)
}

func (l *logic) launch() error {
	program := "coda-windows"
	if self, err := os.Executable(); err == nil {
		if beside := filepath.Join(filepath.Dir(self), program); exec.Command(beside).Err == nil {
			if _, err := os.Stat(beside); err == nil {
				program = beside
			}
		}
	}
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	syscall.SetNonblock(pair[0], true)
	ours, theirs := os.NewFile(uintptr(pair[0]), "logic"), os.NewFile(uintptr(pair[1]), "display")
	defer theirs.Close()
	c := exec.Command(program)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	c.ExtraFiles = []*os.File{theirs}
	if err := c.Start(); err != nil {
		ours.Close()
		return err
	}
	l.process, l.sent, l.answered = c.Process, 0, 0
	reports, conn := make(chan link.Report, 1024), link.New(ours)
	l.reports = reports
	go func() { // it must never hold up the display
		for r := range reports {
			if conn.Send(r) != nil {
				break
			}
		}
		for range reports {
		}
	}()
	go func() {
		var bad error
		for {
			var a link.Answer
			if bad = conn.Receive(&a); bad != nil {
				break
			}
			l.answers <- a
		}
		c.Process.Kill()
		err := c.Wait()
		ours.Close()
		if err == nil {
			err = bad
		}
		l.ended <- err
	}()
	return nil
}

func (l *logic) report(r link.Report) {
	if l.reports == nil {
		return
	}
	if l.sent == l.answered {
		l.timer.Reset(patience)
	}
	l.sent++
	r.N = l.sent
	select {
	case l.reports <- r:
	default:
		l.process.Kill() // far behind
	}
}

func (l *logic) answer(desk *apps.Desk, a link.Answer) {
	if l.reports == nil {
		return // said before it ended
	}
	l.answered = a.N
	if l.answered == l.sent {
		l.timer.Stop()
	} else {
		l.timer.Reset(patience)
		a.Scene = nil // a newer one is coming, which knows more
	}
	desk.Apply(a)
}

// tick tells where a dragged window is, once the last answer is there.
func (l *logic) tick(desk *apps.Desk) {
	if l.reports != nil && l.sent == l.answered {
		desk.TellDrag()
	}
}

func (l *logic) late(desk *apps.Desk) {
	if l.waiting {
		l.start(desk)
	} else if l.reports != nil {
		log.Print("the window logic does not answer; it is started again")
		l.process.Kill()
	}
}

func (l *logic) over(desk *apps.Desk, err error) {
	if l.reports != nil {
		close(l.reports)
		l.reports = nil
	}
	for len(l.answers) > 0 { // all it said is here by now, and void
		<-l.answers
	}
	if l.closing {
		return
	}
	if time.Since(l.begun) > healthy {
		l.failures = 0
	}
	l.failures++
	if !errors.Is(err, os.ErrClosed) {
		log.Printf("the window logic has ended: %v", err)
	}
	desk.Detach()
	// At once the first time, then ever more slowly.
	l.waiting = true
	l.timer.Reset(min(time.Duration(l.failures-1)*time.Second, 30*time.Second) + time.Millisecond)
}

func (l *logic) stop() {
	l.closing = true
	if l.process != nil {
		l.process.Kill()
	}
}
