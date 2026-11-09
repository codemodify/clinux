package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func networkPolicy(s string) (map[string]bool, error) {
	p := map[string]bool{}
	if s == "offline" {
		return p, nil
	}
	for _, part := range strings.Split(s, ",") {
		if part != "internet" && part != "local" && part != "host" {
			return nil, fmt.Errorf("unsupported network permission %q", part)
		}
		if p[part] {
			return nil, errors.New("duplicate network permission")
		}
		p[part] = true
	}
	if len(p) == 0 {
		return nil, errors.New("empty network policy")
	}
	return p, nil
}
func networkRules(policy string) (string, error) {
	p, err := networkPolicy(policy)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("table inet coda_sandbox {\n chain output { type filter hook output priority 0; policy drop;\n oifname \"lo\" accept\n")
	// DNS is supplied by the unprivileged transport, never an arbitrary
	// application-selected host socket. No service ports are published.
	b.WriteString(" ip daddr 10.0.2.3 udp dport 53 accept\n ip daddr 10.0.2.3 tcp dport 53 accept\n ip6 daddr { fec0::3, fd00::3 } udp dport 53 accept\n ip6 daddr { fec0::3, fd00::3 } tcp dport 53 accept\n")
	b.WriteString(" icmpv6 type { nd-router-solicit, nd-neighbor-solicit, nd-neighbor-advert } accept\n")
	var connected4, connected6 []string
	host4 := []string{"10.0.2.2"}
	host6 := []string{"fec0::2", "fd00::2"}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		ip, prefix, err := net.ParseCIDR(a.String())
		if err != nil {
			return "", err
		}
		if ip.IsLoopback() || ip.IsUnspecified() {
			continue
		}
		if ip.To4() != nil {
			host4 = append(host4, ip.String())
			connected4 = append(connected4, prefix.String())
		} else {
			host6 = append(host6, ip.String())
			connected6 = append(connected6, prefix.String())
		}
	}
	sort.Strings(connected4)
	sort.Strings(connected6)
	sort.Strings(host4)
	sort.Strings(host6)
	hostAction := "drop"
	if p["host"] {
		hostAction = "accept"
	}
	fmt.Fprintf(&b, " ip daddr { %s } %s\n ip6 daddr { %s } %s\n", strings.Join(host4, ", "), hostAction, strings.Join(host6, ", "), hostAction)
	b.WriteString(" ip daddr { 0.0.0.0/8, 127.0.0.0/8, 192.0.0.0/24, 192.0.2.0/24, 198.18.0.0/15, 198.51.100.0/24, 203.0.113.0/24, 224.0.0.0/4, 240.0.0.0/4 } drop\n")
	localAction := "drop"
	if p["local"] {
		localAction = "accept"
	}
	fmt.Fprintf(&b, " ip daddr { 10.0.0.0/8, 100.64.0.0/10, 169.254.0.0/16, 172.16.0.0/12, 192.168.0.0/16 } %s\n ip6 daddr { fc00::/7, fe80::/10 } %s\n", localAction, localAction)
	for _, item := range []struct {
		family   string
		prefixes []string
	}{{"ip", connected4}, {"ip6", connected6}} {
		if len(item.prefixes) > 0 {
			fmt.Fprintf(&b, " %s daddr { %s } %s\n", item.family, strings.Join(item.prefixes, ", "), localAction)
		}
	}
	// IPv6 only permits global unicast for Internet; mapped IPv4, loopback,
	// multicast, unspecified, link-local and ULA cannot bypass IPv4 policy.
	if p["internet"] {
		b.WriteString(" meta nfproto ipv4 accept\n ip6 daddr 2000::/3 accept\n")
	}
	b.WriteString(" }\n}\n")
	return b.String(), nil
}
func startNetwork(pid int, policy string) (*networkHandle, error) {
	p, err := networkPolicy(policy)
	if err != nil {
		return nil, err
	}
	if len(p) == 0 {
		return nil, nil
	}
	watchFD, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("network change monitor unavailable: %w", err)
	}
	if err = syscall.Bind(watchFD, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: 0x110}); err != nil {
		syscall.Close(watchFD)
		return nil, err
	}
	if err = syscall.SetNonblock(watchFD, true); err != nil {
		syscall.Close(watchFD)
		return nil, err
	}
	watchFile := os.NewFile(uintptr(watchFD), "network-changes")
	keepWatch := false
	defer func() {
		if !keepWatch {
			watchFile.Close()
		}
	}()
	rules, err := networkRules(policy)
	if err != nil {
		return nil, err
	}
	for _, tool := range []string{"slirp4netns", "nft", "nsenter"} {
		if _, err = exec.LookPath(tool); err != nil {
			return nil, fmt.Errorf("network grant requires %s; launch refused", tool)
		}
	}
	// Enter only the sandbox's namespaces; nft never sees the host network
	// namespace. Keep namespace-scoped capabilities until nft configures it.
	netns, err := os.Open(fmt.Sprintf("/proc/%d/ns/net", pid))
	if err != nil {
		return nil, err
	}
	defer netns.Close()
	owner, err := networkOwner(netns)
	if err != nil {
		return nil, err
	}
	defer owner.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "nsenter", "--user=/proc/self/fd/3", "--preserve-credentials", "--keep-caps", "--", "nsenter", "--net=/proc/self/fd/4", "--", "nft", "-f", "-")
	c.ExtraFiles = []*os.File{owner, netns}
	c.Stdin = strings.NewReader(rules)
	if out, err := c.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("network policy setup failed closed: %w: %s", err, out)
	}
	readyR, readyW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer readyR.Close()
	args := []string{"--configure", "--enable-ipv6", "--enable-sandbox", "--enable-seccomp", "--ready-fd=3", "--userns-path=/proc/self/fd/4"}
	if !p["host"] {
		args = append(args, "--disable-host-loopback")
	}
	args = append(args, "--netns-type=path", "/proc/self/fd/5", "tap0")
	helperArgs := append([]string{"--user=/proc/self/fd/4", "--preserve-credentials", "--keep-caps", "--", "slirp4netns"}, args...)
	helper := exec.Command("nsenter", helperArgs...)
	helperOwner, err := networkOwner(netns)
	if err != nil {
		readyW.Close()
		return nil, err
	}
	defer helperOwner.Close()
	helper.ExtraFiles = []*os.File{readyW, helperOwner, netns}
	helper.Stdout = os.Stderr
	helper.Stderr = os.Stderr
	if err = helper.Start(); err != nil {
		readyW.Close()
		return nil, err
	}
	readyW.Close()
	readyR.SetReadDeadline(time.Now().Add(15 * time.Second))
	var signal [1]byte
	if _, err = readyR.Read(signal[:]); err != nil {
		helper.Process.Kill()
		helper.Wait()
		return nil, fmt.Errorf("network transport did not become ready: %w", err)
	}
	// slirp's ready byte covers tap setup; IPv6 router advertisement and DAD
	// complete later. Do not report a usable dual-stack launch before then.
	ipv6Deadline := time.Now().Add(10 * time.Second)
	for {
		addresses, e1 := os.ReadFile(fmt.Sprintf("/proc/%d/net/if_inet6", pid))
		routes, e2 := os.ReadFile(fmt.Sprintf("/proc/%d/net/ipv6_route", pid))
		addressReady, routeReady := false, false
		for _, line := range strings.Split(string(addresses), "\n") {
			f := strings.Fields(line)
			if len(f) == 6 && f[5] == "tap0" && f[3] == "00" {
				flags, _ := strconv.ParseUint(f[4], 16, 32)
				if flags&0x40 == 0 {
					addressReady = true
				}
			}
		}
		for _, line := range strings.Split(string(routes), "\n") {
			f := strings.Fields(line)
			if len(f) >= 10 && f[0] == strings.Repeat("0", 32) && f[1] == "00" && f[len(f)-1] == "tap0" {
				routeReady = true
			}
		}
		if e1 == nil && e2 == nil && addressReady && routeReady {
			break
		}
		if e1 != nil || e2 != nil || time.Now().After(ipv6Deadline) {
			helper.Process.Kill()
			helper.Wait()
			return nil, errors.New("network transport did not establish IPv6; launch refused")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if current, e := networkRules(policy); e != nil || current != rules {
		helper.Process.Kill()
		helper.Wait()
		return nil, errors.New("host addresses changed during network setup; retry launch")
	}
	handle := &networkHandle{cmd: helper, watch: watchFile, done: make(chan struct{})}
	keepWatch = true
	go handle.monitor(policy, rules)
	return handle, nil
}

type networkHandle struct {
	cmd   *exec.Cmd
	watch *os.File
	done  chan struct{}
	once  sync.Once
}

func (h *networkHandle) Close() {
	h.once.Do(func() { close(h.done); h.watch.Close(); h.cmd.Process.Kill(); h.cmd.Wait() })
}
func (h *networkHandle) monitor(policy, initial string) {
	// Subscribe before address collection so setup-time changes are queued too.
	// Disconnect transport while preserving application state and unsaved work.
	b := make([]byte, 8192)
	for {
		_, err := h.watch.Read(b)
		select {
		case <-h.done:
			return
		default:
		}
		current, e := networkRules(policy)
		if err != nil || e != nil || current != initial {
			h.cmd.Process.Kill()
			fmt.Fprintln(os.Stderr, "coda-sandbox: network addresses changed or monitoring failed; network transport disconnected. Restart the program to apply current network policy.")
			return
		}
	}
}
