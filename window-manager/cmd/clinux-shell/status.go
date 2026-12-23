package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	dbus "goframework.io/system-dbus"
)

// status is what the panel shows of the machine.
type status struct {
	Sound      bool // there is something to hear with
	Volume     int  // percent
	Muted      bool
	Light      int // of the screen, percent, or -1
	Battery    int // percent, or -1
	Charging   bool
	Net        string // "wifi", "wired" or ""
	Wifi       string // the name of the network
	Bars       int    // 0 to 3
	HasWifi    bool
	WifiOn     bool
	Bluetooth  bool // there is an adapter
	BlueOn     bool
	BlueDevice string // connected
	// Recording and Filming are the apps using the microphone and a camera now, by name,
	// separated by ", "; "" for none.
	Recording, Filming string
}

// machine reads and changes it. It tells of every change.
type machine struct {
	tell   func(status)
	last   status
	again  chan string // what to look at
	v4l2   []string    // the programs that hold a camera's device, by name
	piped  []string    // the apps filming through PipeWire
	cams   chan []string
	system *dbus.Conn
}

func (m *machine) look(what string) {
	select {
	case m.again <- what:
	default:
	}
}

// watch runs as long as the shell.
func (m *machine) watch() {
	m.last = status{Light: -1, Battery: -1}
	var err error
	if m.system, err = dbus.ConnectSystemBus(context.Background()); err != nil {
		log.Printf("nothing is known of networks and Bluetooth: %v", err)
	} else {
		for _, name := range []string{"org.freedesktop.network1", "net.connman.iwd", "org.bluez"} {
			if _, err := m.system.SubscribeFunc(context.Background(), func(*dbus.Message) { m.look("net") }, dbus.Match{Sender: name}); err != nil {
				log.Printf("changes of %s are not seen: %v", name, err)
			}
		}
	}
	go m.listen()
	m.cams = make(chan []string)
	go m.cameras()
	tick := time.NewTicker(15 * time.Second)
	m.read("")
	for {
		what := "power"
		select {
		case <-tick.C:
		case m.v4l2 = <-m.cams:
			what = "camera"
		case what = <-m.again:
			time.Sleep(50 * time.Millisecond) // more often comes at once
		}
		wanted := map[string]bool{what: true}
		if what == "power" && !m.last.Sound {
			// The sound may have come before its changes were listened to.
			wanted["sound"] = true
		}
		for len(m.again) > 0 {
			wanted[<-m.again] = true
		}
		for w := range wanted {
			m.read(w)
		}
	}
}

// listen has the sound looked at whenever it changes.
func (m *machine) listen() {
	for {
		// PipeWire tells what changes as JSON; only volumes, muting and the default
		// devices matter here.
		c := exec.Command("pw-dump", "--monitor", "--no-colors")
		out, err := c.StdoutPipe()
		if err == nil {
			err = c.Start()
		}
		if err != nil {
			log.Printf("changes of the sound are not seen: %v", err)
			return
		}
		m.look("sound")
		for lines := bufio.NewScanner(out); lines.Scan(); {
			if s := lines.Text(); strings.Contains(s, `"channelVolumes"`) || strings.Contains(s, `"mute"`) || strings.Contains(s, "default.audio.sink") ||
				strings.Contains(s, `"state"`) || strings.Contains(s, "Stream/Input/") {
				m.look("sound")
			}
		}
		c.Wait()
		time.Sleep(5 * time.Second)
	}
}

func (m *machine) read(what string) {
	s := m.last
	if what == "" || what == "sound" {
		out, err := exec.Command("wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@").Output()
		s.Volume, s.Muted, s.Sound = volume(string(out))
		s.Sound = s.Sound && err == nil
		if dump, err := exec.Command("pw-dump", "--no-colors").Output(); err == nil {
			recording, filming := streams(dump)
			s.Recording, m.piped = strings.Join(recording, ", "), filming
		}
	}
	if what == "" || what == "sound" || what == "camera" {
		s.Filming = strings.Join(slices.Compact(slices.Sorted(slices.Values(slices.Concat(m.piped, m.v4l2)))), ", ")
	}
	if what == "" || what == "power" {
		s.Battery, s.Charging = battery0("/sys/class/power_supply")
		s.Light, _, _ = light("/sys/class/backlight")
	}
	if what == "" || what == "net" {
		s.Net = route("/proc/net", "/sys/class/net")
		m.wireless(&s)
	}
	if s != m.last || what == "" {
		m.last = s
		m.tell(s)
	}
}

// volume reads "Volume: 0.45 [MUTED]".
func volume(s string) (percent int, muted, ok bool) {
	f := strings.Fields(s)
	if len(f) < 2 || f[0] != "Volume:" {
		return 0, false, false
	}
	v, err := strconv.ParseFloat(f[1], 64)
	return int(v*100 + 0.5), len(f) > 2, err == nil
}

func number(path string) (int, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return n, err == nil
}

// battery0 is how full the batteries of the machine are, not those of a mouse.
func battery0(folder string) (percent int, charging bool) {
	all, _ := os.ReadDir(folder)
	total, n := 0, 0
	for _, e := range all {
		dir := filepath.Join(folder, e.Name())
		kind, _ := os.ReadFile(filepath.Join(dir, "type"))
		scope, _ := os.ReadFile(filepath.Join(dir, "scope"))
		if strings.TrimSpace(string(kind)) != "Battery" || strings.TrimSpace(string(scope)) == "Device" {
			continue
		}
		if v, ok := number(filepath.Join(dir, "capacity")); ok {
			total, n = total+min(max(v, 0), 100), n+1
			state, _ := os.ReadFile(filepath.Join(dir, "status"))
			if s := strings.TrimSpace(string(state)); s == "Charging" || s == "Full" || s == "Not charging" {
				charging = true
			}
		}
	}
	if n == 0 {
		return -1, false
	}
	return total / n, charging
}

// light is how bright the screen is, and the name and the most of what makes it so.
func light(folder string) (percent int, name string, most int) {
	all, _ := os.ReadDir(folder)
	for _, e := range all {
		now, ok := number(filepath.Join(folder, e.Name(), "brightness"))
		full, ok2 := number(filepath.Join(folder, e.Name(), "max_brightness"))
		if ok && ok2 && full > 0 {
			return (now*100 + full/2) / full, e.Name(), full
		}
	}
	return -1, "", 0
}

// route says what the way out of this machine is: "wifi", "wired" or "".
func route(proc, class string) string {
	found := ""
	see := func(name string) {
		if _, err := os.Stat(filepath.Join(class, name, "wireless")); err == nil {
			found = "wifi"
		} else if found == "" {
			found = "wired"
		}
	}
	four, _ := os.ReadFile(filepath.Join(proc, "route"))
	for _, l := range strings.Split(string(four), "\n") {
		if f := strings.Fields(l); len(f) > 7 && f[1] == "00000000" && f[7] == "00000000" {
			see(f[0])
		}
	}
	six, _ := os.ReadFile(filepath.Join(proc, "ipv6_route"))
	for _, l := range strings.Split(string(six), "\n") {
		f := strings.Fields(l)
		if len(f) < 10 || f[1] != "00" || f[9] == "lo" {
			continue
		}
		if b, err := hex.DecodeString(f[0]); err == nil && len(b) == 16 && netip.AddrFrom16([16]byte(b)).IsUnspecified() {
			see(f[9])
		}
	}
	return found
}

type objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (m *machine) objects(service string) objects {
	if m.system == nil {
		return nil
	}
	ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	if here, err := m.system.NameHasOwner(ctx, service); err != nil || !here {
		return nil
	}
	var all objects
	if err := m.system.Object(service, "/").Call(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects").Store(&all); err != nil {
		return nil
	}
	return all
}

func value[T any](v dbus.Variant) T {
	t, _ := v.Value().(T)
	return t
}

// wireless reads what there is about Wi-Fi and Bluetooth.
func (m *machine) wireless(s *status) {
	s.HasWifi, s.WifiOn, s.Wifi, s.Bars = false, false, "", 0
	all := m.objects("net.connman.iwd")
	for path, o := range all {
		if d := o["net.connman.iwd.Device"]; d != nil {
			s.HasWifi = true
			s.WifiOn = s.WifiOn || value[bool](d["Powered"])
		}
		to := value[dbus.ObjectPath](o["net.connman.iwd.Station"]["ConnectedNetwork"])
		if to == "" {
			continue
		}
		s.Wifi = value[string](all[to]["net.connman.iwd.Network"]["Name"])
		s.Bars = 3
		var near []struct {
			Path   dbus.ObjectPath
			Signal int16
		}
		ctx, done := context.WithTimeout(context.Background(), time.Second)
		m.system.Object("net.connman.iwd", path).Call(ctx, "net.connman.iwd.Station.GetOrderedNetworks").Store(&near)
		done()
		for _, n := range near {
			if n.Path == to {
				s.Bars = bars(int(n.Signal))
			}
		}
	}
	s.Bluetooth, s.BlueOn, s.BlueDevice = false, false, ""
	var names []string
	for _, o := range m.objects("org.bluez") {
		if a := o["org.bluez.Adapter1"]; a != nil {
			s.Bluetooth = true
			s.BlueOn = s.BlueOn || value[bool](a["Powered"])
		}
		if d := o["org.bluez.Device1"]; value[bool](d["Connected"]) {
			names = append(names, value[string](d["Alias"]))
		}
	}
	slices.Sort(names)
	s.BlueDevice = strings.Join(names, ", ")
}

// bars is how good a signal is, given in hundredths of dBm.
func bars(signal int) int {
	switch {
	case signal >= -6000:
		return 3
	case signal >= -7200:
		return 2
	}
	return 1
}

// power turns all adapters of a kind on or off.
func (m *machine) power(service, kind string, on bool) {
	for path, o := range m.objects(service) {
		if o[kind] == nil {
			continue
		}
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		if err := m.system.Object(service, path).SetProperty(ctx, kind+".Powered", on); err != nil {
			log.Printf("%s: %v", service, err)
		}
		done()
	}
	m.look("net")
}

// setLight asks logind, which lets the person at the screen do it.
func (m *machine) setLight(percent int) {
	_, name, most := light("/sys/class/backlight")
	if name == "" || m.system == nil {
		return
	}
	ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	r := m.system.Object("org.freedesktop.login1", "/org/freedesktop/login1/session/auto").
		Call(ctx, "org.freedesktop.login1.Session.SetBrightness", "backlight", name, uint32(max(percent*most/100, 1)))
	if r.Err != nil {
		log.Printf("the brightness: %v", r.Err)
	}
	m.look("power")
}

func (m *machine) setVolume(percent int) {
	exec.Command("wpctl", "set-volume", "-l", "1", "@DEFAULT_AUDIO_SINK@", strconv.Itoa(percent)+"%").Run()
	m.look("sound")
}

func (m *machine) mute() {
	exec.Command("wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", "toggle").Run()
	m.look("sound")
}

// streams are the apps recording from a microphone and from a camera through PipeWire,
// by name, from what pw-dump says.
func streams(dump []byte) (recording, filming []string) {
	var objects []struct {
		Type string `json:"type"`
		Info struct {
			State string         `json:"state"`
			Props map[string]any `json:"props"`
		} `json:"info"`
	}
	if json.Unmarshal(dump, &objects) != nil {
		return nil, nil
	}
	for _, o := range objects {
		if o.Type != "PipeWire:Interface:Node" || o.Info.State != "running" {
			continue
		}
		name, _ := o.Info.Props["application.name"].(string)
		if name == "" {
			name, _ = o.Info.Props["node.name"].(string)
		}
		switch o.Info.Props["media.class"] {
		case "Stream/Input/Audio":
			recording = append(recording, name)
		case "Stream/Input/Video":
			filming = append(filming, name)
		}
	}
	slices.Sort(recording)
	slices.Sort(filming)
	return slices.Compact(recording), slices.Compact(filming)
}

// cameras looks every few seconds for the programs that hold a camera's device, where
// the machine has a camera: an app may read it without PipeWire.
func (m *machine) cameras() {
	var last []string
	for range time.Tick(5 * time.Second) {
		var users []string
		if nodes, _ := filepath.Glob("/dev/video*"); len(nodes) > 0 {
			users = cameraUsers("/proc")
		}
		if !slices.Equal(users, last) {
			last = users
			m.cams <- users
		}
	}
}

// cameraUsers are the programs, by name, with a camera's device open: those of the
// person's own that /proc shows.
func cameraUsers(proc string) []string {
	var out []string
	pids, _ := os.ReadDir(proc)
	for _, p := range pids {
		if p.Name()[0] < '0' || p.Name()[0] > '9' {
			continue
		}
		fds, _ := os.ReadDir(filepath.Join(proc, p.Name(), "fd"))
		for _, fd := range fds {
			if to, err := os.Readlink(filepath.Join(proc, p.Name(), "fd", fd.Name())); err == nil && strings.HasPrefix(to, "/dev/video") {
				comm, _ := os.ReadFile(filepath.Join(proc, p.Name(), "comm"))
				out = append(out, strings.TrimSpace(string(comm)))
				break
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
