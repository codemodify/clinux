package main

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	dl "goframework.io/system-native-dl"
)

// PAM is reached without C, through goframework's dynamic loading. One process opens
// one PAM conversation, so its callback is made once (the framework keeps at most
// 1024 for the life of a program).

// What PAM asks, and its flags and items, from its C header.
const (
	pamHidden  = 1 // a password
	pamAsked   = 2 // something that may be seen
	pamProblem = 3
	pamInfo    = 4

	pamConversation = 19

	pamTTY = 3 // PAM_TTY

	pamEstablishCred = 0x2 // PAM_ESTABLISH_CRED
	pamDeleteCred    = 0x4 // PAM_DELETE_CRED
)

// conversation is struct pam_conv, message struct pam_message, reply struct pam_response.
type (
	conversation struct{ talk, data uintptr }
	message      struct {
		style int32
		text  uintptr
	}
	reply struct {
		text uintptr
		code int32
	}
)

// at is memory of C.
func at[T any](p uintptr) *T { return (*T)(*(*unsafe.Pointer)(unsafe.Pointer(&p))) }

// pam is one person's PAM transaction, from start to end.
type pam struct {
	call   map[string]uintptr
	calloc uintptr
	free   uintptr
	handle *uintptr
	conv   *conversation
	pin    runtime.Pinner
	// ask puts PAM's question to the person: hidden for a password; ok is false when
	// they give up. tell passes on what PAM only says.
	ask  func(text string, hidden bool) (answer []byte, ok bool)
	tell func(text string, problem bool)
}

var pamCalls = []string{"pam_start", "pam_end", "pam_authenticate", "pam_acct_mgmt", "pam_setcred",
	"pam_open_session", "pam_close_session", "pam_set_item", "pam_putenv", "pam_getenvlist", "pam_strerror"}

// startPAM begins a transaction for a user with a service of pam.d. The thread is kept
// to the end, as PAM keeps things by thread.
func startPAM(service, user string, ask func(string, bool) ([]byte, bool), tell func(string, bool)) (*pam, error) {
	runtime.LockOSThread()
	lib, err := dl.Open("libpam.so.0")
	if err != nil {
		return nil, fmt.Errorf("PAM cannot be reached: %w", err)
	}
	libc, err := dl.Open("libc.so.6")
	if err != nil {
		return nil, err
	}
	p := &pam{call: map[string]uintptr{}, ask: ask, tell: tell, handle: new(uintptr)}
	for _, name := range pamCalls {
		if p.call[name] = lib.Symbol(name); p.call[name] == 0 {
			return nil, errors.New("libpam has no " + name)
		}
	}
	if p.calloc, p.free = libc.Symbol("calloc"), libc.Symbol("free"); p.calloc == 0 || p.free == 0 {
		return nil, errors.New("the C library has no calloc or free")
	}
	talk, err := dl.NewCallback(p.converse)
	if err != nil {
		return nil, err
	}
	p.conv = &conversation{talk: talk}
	name, who := dl.CString(service), dl.CString(user)
	p.pin.Pin(p.conv)
	p.pin.Pin(p.handle)
	p.pin.Pin(name)
	p.pin.Pin(who)
	if r := int32(dl.Call(p.call["pam_start"], ptr(name), ptr(who), ptr(p.conv), ptr(p.handle))); r != 0 {
		return nil, fmt.Errorf("PAM does not start (%d)", r)
	}
	return p, nil
}

func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

// converse answers PAM's questions with ask, and passes on what it says with tell.
func (p *pam) converse(a *dl.CallbackArgs) {
	n, messages, replies := int(int32(a.Ints[0])), a.Ints[1], a.Ints[2]
	a.R1 = pamConversation
	if n <= 0 || n > 32 {
		return
	}
	all := dl.Call(p.calloc, uintptr(n), unsafe.Sizeof(reply{})) // PAM frees it, and the texts
	if all == 0 {
		return
	}
	for i := range uintptr(n) {
		m := at[message](*at[uintptr](messages + i*unsafe.Sizeof(uintptr(0))))
		text := strings.TrimSpace(dl.GoString(m.text))
		switch m.style {
		case pamHidden, pamAsked:
			answer, ok := p.ask(text, m.style == pamHidden)
			if !ok {
				clear(answer)
				dl.Call(p.free, all)
				return
			}
			c := dl.Call(p.calloc, uintptr(len(answer)+1), 1)
			if c == 0 {
				clear(answer)
				dl.Call(p.free, all)
				return
			}
			copy(dl.Bytes(c, len(answer)), answer)
			clear(answer)
			at[reply](all + i*unsafe.Sizeof(reply{})).text = c
		case pamProblem, pamInfo:
			p.tell(text, m.style == pamProblem)
		}
	}
	*at[uintptr](replies) = all
	a.R1 = 0
}

// do calls one of PAM's steps on the transaction.
func (p *pam) do(name string, args ...uintptr) error {
	if r := int32(dl.Call(p.call[name], append([]uintptr{*p.handle}, args...)...)); r != 0 {
		return &pamError{step: name, code: r, text: dl.GoString(dl.Call(p.call["pam_strerror"], *p.handle, uintptr(r)))}
	}
	return nil
}

type pamError struct {
	step string
	code int32
	text string
}

func (e *pamError) Error() string { return e.text }

func (p *pam) setTTY(tty string) error {
	c := dl.CString(tty)
	defer runtime.KeepAlive(c)
	return p.do("pam_set_item", pamTTY, ptr(c))
}

func (p *pam) putenv(name, value string) error {
	c := dl.CString(name + "=" + value)
	defer runtime.KeepAlive(c)
	return p.do("pam_putenv", ptr(c))
}

// env is what PAM's modules set for the session, as NAME=value.
func (p *pam) env() []string {
	list := dl.Call(p.call["pam_getenvlist"], *p.handle)
	if list == 0 {
		return nil
	}
	var out []string
	for i := uintptr(0); ; i++ {
		item := *at[uintptr](list + i*unsafe.Sizeof(uintptr(0)))
		if item == 0 {
			break
		}
		out = append(out, dl.GoString(item))
		dl.Call(p.free, item)
	}
	dl.Call(p.free, list)
	return out
}

// end finishes the transaction with the result of its last step.
func (p *pam) end(last error) {
	code := int32(0)
	var e *pamError
	if errors.As(last, &e) {
		code = e.code
	} else if last != nil {
		code = 4 // PAM_SYSTEM_ERR
	}
	dl.Call(p.call["pam_end"], *p.handle, uintptr(code))
	runtime.KeepAlive(p.conv)
	p.pin.Unpin()
	runtime.UnlockOSThread()
}
