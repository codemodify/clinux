package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	dl "goframework.io/system-native-dl"
)

// service is the file in pam.d that says how a person is recognised.
const service = "clinux-lock"

// What PAM asks for, and its answers, from its C header.
const (
	pamHidden = 1 // a password
	pamAsked  = 2 // something that may be seen
	pamError  = 3
	pamInfo   = 4

	pamConversation = 19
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

// The conversation PAM calls back is made once: the framework keeps at most 1024 such
// callbacks for the life of a program. Checks take turns, and the one running keeps
// its password and PAM's words here.
var (
	turn     sync.Mutex
	talkOnce sync.Once
	pamTalk  uintptr
	talkErr  error
	calloc   uintptr
	asked    []byte   // the password of the check running
	words    []string // what PAM had to say to it
)

func conversationOnce() {
	libc, err := dl.Open("libc.so.6")
	if err != nil {
		talkErr = err
		return
	}
	if calloc = libc.Symbol("calloc"); calloc == 0 {
		talkErr = errors.New("the C library has no calloc")
		return
	}
	pamTalk, talkErr = dl.NewCallback(func(a *dl.CallbackArgs) {
		n, messages, replies := int(int32(a.Ints[0])), a.Ints[1], a.Ints[2]
		a.R1 = pamConversation
		if n <= 0 || n > 32 {
			return
		}
		all := dl.Call(calloc, uintptr(n), unsafe.Sizeof(reply{})) // PAM frees it, and the texts
		if all == 0 {
			return
		}
		for i := range uintptr(n) {
			m := at[message](*at[uintptr](messages + i*unsafe.Sizeof(uintptr(0))))
			switch m.style {
			case pamHidden, pamAsked:
				text := dl.Call(calloc, uintptr(len(asked)+1), 1)
				if text == 0 {
					return
				}
				copy(dl.Bytes(text, len(asked)), asked)
				at[reply](all + i*unsafe.Sizeof(reply{})).text = text
			case pamError, pamInfo:
				words = append(words, strings.TrimSpace(dl.GoString(m.text)))
			}
		}
		*at[uintptr](replies) = all
		a.R1 = 0
	})
}

// check says whether it is the password of a person, and what PAM has to say about it.
// The password is not kept.
func check(user string, password []byte) (said string, err error) {
	pam, err := dl.Open("libpam.so.0")
	if err != nil {
		return "", fmt.Errorf("passwords cannot be checked: %w", err)
	}
	call := map[string]uintptr{}
	for _, name := range []string{"pam_start", "pam_authenticate", "pam_acct_mgmt", "pam_end", "pam_strerror"} {
		if call[name] = pam.Symbol(name); call[name] == 0 {
			return "", errors.New("libpam has no " + name)
		}
	}
	if talkOnce.Do(conversationOnce); talkErr != nil {
		return "", talkErr
	}
	turn.Lock()
	defer turn.Unlock()
	asked, words = password, nil
	defer func() { asked, words = nil, nil }()

	runtime.LockOSThread() // PAM keeps things by thread
	defer runtime.UnlockOSThread()
	conv := &conversation{talk: pamTalk}
	handle := new(uintptr)
	var pin runtime.Pinner
	defer pin.Unpin()
	name, who := dl.CString(service), dl.CString(user)
	pin.Pin(conv)
	pin.Pin(handle)
	pin.Pin(name)
	pin.Pin(who)
	ptr := func(p unsafe.Pointer) uintptr { return uintptr(p) }
	if r := int32(dl.Call(call["pam_start"], ptr(unsafe.Pointer(name)), ptr(unsafe.Pointer(who)), ptr(unsafe.Pointer(conv)), ptr(unsafe.Pointer(handle)))); r != 0 {
		return "", fmt.Errorf("PAM does not start (%d)", r)
	}
	r := int32(dl.Call(call["pam_authenticate"], *handle, 0))
	if r == 0 {
		r = int32(dl.Call(call["pam_acct_mgmt"], *handle, 0))
	}
	if r != 0 {
		err = errors.New(dl.GoString(dl.Call(call["pam_strerror"], *handle, uintptr(r))))
	}
	dl.Call(call["pam_end"], *handle, uintptr(r))
	runtime.KeepAlive(conv)
	return strings.Join(words, "\n"), err
}

// selfTest is for the health check of a new system: all that is needed is there.
func selfTest() error {
	if _, err := os.Stat("/usr/lib/pam.d/" + service); err != nil {
		return err
	}
	// A wrong password, or another answer of PAM: it works.
	_, err := check("nobody", []byte("x"))
	if err != nil && strings.HasPrefix(err.Error(), "PAM does not start") {
		return err
	}
	return nil
}
