package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
)

// person is somebody who can log in.
type person struct{ login, name string }

// people are those of this machine: not its services.
func people(passwd string) []person {
	data, err := os.ReadFile(passwd)
	if err != nil {
		return nil
	}
	var all []person
	for lines := bufio.NewScanner(strings.NewReader(string(data))); lines.Scan(); {
		f := strings.Split(lines.Text(), ":")
		if len(f) < 7 {
			continue
		}
		id, err := strconv.Atoi(f[2])
		if err != nil || id < 1000 || id >= 60000 || strings.HasSuffix(f[6], "/nologin") || strings.HasSuffix(f[6], "/false") {
			continue
		}
		p := person{login: f[0]}
		p.name, _, _ = strings.Cut(f[4], ",")
		if p.name == "" {
			p.name = p.login
		}
		all = append(all, p)
	}
	return all
}

// called is the person with a login.
func called(all []person, login string) person {
	if i := slices.IndexFunc(all, func(p person) bool { return p.login == login }); i >= 0 {
		return all[i]
	}
	return person{login: login, name: login}
}

// greet has clinux-login (greetd's protocol) log somebody in, and begin the session when the login screen has ended.
// what it says on the way is told.
func greet(login string, password []byte, command []string) (said string, err error) {
	c, err := net.Dial("unix", os.Getenv("GREETD_SOCK"))
	if err != nil {
		return "", err
	}
	defer c.Close()
	return greetOver(c, login, password, command)
}

var errWrong = errors.New("wrong password")

func greetOver(c io.ReadWriter, login string, password []byte, command []string) (string, error) {
	var words []string
	ask := map[string]any{"type": "create_session", "username": login}
	for range 32 { // it does not go on for ever
		a, err := exchange(c, ask)
		if err != nil {
			return "", err
		}
		switch a.Type {
		case "success":
			if ask["type"] == "start_session" {
				return strings.Join(words, "\n"), nil
			}
			ask = map[string]any{"type": "start_session", "cmd": command, "env": []string{}}
			continue
		case "auth_message":
			ask = map[string]any{"type": "post_auth_message_response"}
			switch a.Kind {
			case "secret", "visible":
				ask["response"] = string(password)
			default:
				words = append(words, a.Message)
			}
			continue
		case "error":
			exchange(c, map[string]any{"type": "cancel_session"}) // for the next try
			if a.Error == "auth_error" {
				return strings.Join(words, "\n"), errWrong
			}
			return strings.Join(words, "\n"), errors.New(a.Description)
		}
		return "", errors.New("the login service says something that is not known: " + a.Type)
	}
	return "", errors.New("the login service asks too much")
}

type greetAnswer struct {
	Type        string `json:"type"`
	Error       string `json:"error_type"`
	Description string `json:"description"`
	Kind        string `json:"auth_message_type"`
	Message     string `json:"auth_message"`
}

// exchange sends a message and waits for the answer. Each is JSON after its length.
func exchange(c io.ReadWriter, message any) (greetAnswer, error) {
	var a greetAnswer
	data, err := json.Marshal(message)
	if err != nil {
		return a, err
	}
	out := append(binary.NativeEndian.AppendUint32(nil, uint32(len(data))), data...)
	_, err = c.Write(out)
	clear(out)
	clear(data)
	if err != nil {
		return a, err
	}
	var size [4]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return a, err
	}
	n := binary.NativeEndian.Uint32(size[:])
	if n > 1<<20 {
		return a, errors.New("the login service says too much")
	}
	in := make([]byte, n)
	if _, err := io.ReadFull(c, in); err != nil {
		return a, err
	}
	return a, json.Unmarshal(in, &a)
}
