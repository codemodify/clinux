package main

import (
	"log"
	"os"
	"strings"
	"time"

	"github.com/codemodify/clinux/window-manager/internal/apps"
	"github.com/codemodify/clinux/window-manager/internal/seat"
	"github.com/codemodify/clinux/window-manager/internal/setup"
	"github.com/codemodify/clinux/window-manager/internal/talk"
)

// locking is what the display does about nobody being there: it locks the screens, has a
// program ask for the password, and turns the screens off.
type locking struct {
	lockProgram string
	lockRuns    bool
	lockBegun   time.Time
	lockFails   int
	lockLine    *line
	lockerEnded chan struct{}
	lockTimer   *time.Timer // for the next start, or for giving up before a sleep

	dark     bool     // the screens are off
	delay    *os.File // the machine does not sleep while it is open
	sleeping bool     // it is about to
	endIdle  []func()
}

func (d *display) prepareLock(program string) {
	d.lockProgram, d.lockerEnded = program, make(chan struct{}, 1)
	d.lockTimer = time.NewTimer(time.Hour)
	d.lockTimer.Stop()
	d.desk.Unlocked = func() { go d.seat.Locked(false) }
	d.applyIdle()
	d.applyEffects()
	d.applyFrames()
	d.desk.SetShortcuts(d.settings.Keys)
	d.desk.SetArrange(d.settings.Arrange)
	d.hold()
}

// hold makes the machine wait with sleeping until the screens are locked.
func (d *display) hold() {
	if d.delay != nil {
		return
	}
	var err error
	if d.delay, err = d.seat.Delay("the screen is locked first"); err != nil {
		log.Printf("the machine may sleep before its screen is locked: %v", err)
		d.delay = nil
	}
}

func (d *display) effects() setup.Effects {
	if d.settings.Effects != nil {
		return *d.settings.Effects
	}
	return setup.UsualEffects
}

func (d *display) applyEffects() { d.desk.Effects = apps.Effects(d.effects()) }

func (d *display) idleSettings() setup.Idle {
	if d.settings.Idle != nil {
		return *d.settings.Idle
	}
	return setup.UsualIdle
}

func (d *display) applyIdle() {
	for _, end := range d.endIdle {
		end()
	}
	d.endIdle = nil
	i := d.idleSettings()
	if i.Lock > 0 && !d.greeter && !d.alone {
		d.endIdle = append(d.endIdle, d.desk.WhenIdle(time.Duration(i.Lock)*time.Minute, func(idle bool) {
			if idle {
				d.lock()
			}
		}))
	}
	if i.Dark > 0 {
		d.endIdle = append(d.endIdle, d.desk.WhenIdle(time.Duration(i.Dark)*time.Minute, d.darken))
	}
	d.darken(false)
}

// darken turns the screens off, or on again.
func (d *display) darken(dark bool) {
	if d.dark == dark {
		return
	}
	d.dark = dark
	if !d.active {
		return
	}
	for _, s := range d.screens {
		if dark {
			if err := s.Dark(); err != nil {
				log.Printf("turn %s off: %v", s.Name, err)
			}
		} else {
			s.Forget()
			s.damageAll()
		}
	}
}

// lock locks the screens and has the password asked for.
func (d *display) lock() {
	if d.alone {
		return // an installer has no password to unlock with
	}
	if !d.desk.Locked() {
		d.desk.Lock()
		go d.seat.Locked(true)
	}
	if !d.lockRuns {
		d.startLocker()
	}
}

func (d *display) startLocker() {
	d.lockRuns, d.lockBegun = true, time.Now()
	over := func(err error) {
		if err != nil {
			log.Printf("the lock program has ended: %v", err)
		}
		d.lockerEnded <- struct{}{}
	}
	command := strings.Fields(d.lockProgram)
	if d.greeter {
		command = append(command, "-login")
	}
	l, c, err := d.own(command, true)
	if err != nil {
		over(err)
		return
	}
	d.lockLine, d.desk.News = l, true
	go func() { over(c.Wait()) }()
}

// lockSays carries out what the lock screen wants.
func (d *display) lockSays(o talk.Order) {
	if o.Language != nil {
		d.desk.UseLanguage(*o.Language)
	}
	switch {
	case !o.Unlock:
	case d.greeter:
		d.quit = true // the session begins
	default:
		d.desk.Unlock()
	}
}

// lockerOver starts the lock program again if the screens are still locked. It never gives
// up, as nobody could get back in.
func (d *display) lockerOver() {
	d.lockRuns = false
	if d.lockLine != nil {
		d.lockLine.close()
		d.lockLine = nil
	}
	if !d.desk.Locked() {
		d.lockFails = 0
		return
	}
	if d.lockFails++; time.Since(d.lockBegun) > healthy {
		d.lockFails = 1
	}
	d.lockTimer.Reset(min(time.Duration(d.lockFails)*500*time.Millisecond, 5*time.Second))
}

func (d *display) lockLater() {
	d.letSleep()
	if d.desk.Locked() && !d.lockRuns {
		d.startLocker()
	}
}

// wanted does what logind wants.
func (d *display) wanted(a seat.Ask) {
	switch a {
	case seat.Lock:
		d.lock()
	case seat.Layout:
		d.applyLanguages()
	case seat.Sleep:
		d.lock()
		d.sleeping = true
		d.lockTimer.Reset(2 * time.Second) // logind does not wait for ever either
	case seat.Wake:
		d.sleeping = false
		d.hold()
		d.darken(false)
		d.desk.Touched(time.Now())
		for _, s := range d.screens { // whatever the firmware did to them
			s.renew()
		}
		d.stale = true
	}
}

// readyToSleep lets the machine sleep once nothing of the apps is on the screens.
func (d *display) readyToSleep() {
	if d.sleeping && (d.dark || !d.active || d.desk.LockSeen()) {
		d.letSleep()
	}
}

func (d *display) letSleep() {
	if d.sleeping {
		d.sleeping = false
		if d.delay != nil {
			d.delay.Close()
			d.delay = nil
		}
	}
}
