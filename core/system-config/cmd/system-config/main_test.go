package main

import "testing"

func TestParsePathFollow(t *testing.T) {
	path, follow := parsePathFollow([]string{"display"})
	if path != "display" || follow {
		t.Fatalf("got %q %v", path, follow)
	}
	path, follow = parsePathFollow([]string{"display", "--follow"})
	if path != "display" || !follow {
		t.Fatalf("got %q %v", path, follow)
	}
	path, follow = parsePathFollow([]string{"-f", "network"})
	if path != "network" || !follow {
		t.Fatalf("got %q %v", path, follow)
	}
	path, follow = parsePathFollow(nil)
	if path != "" || follow {
		t.Fatalf("empty args %q %v", path, follow)
	}
}

func TestSecretsMustNotBePassedAsArguments(t *testing.T) {
	for _, in := range []string{`{"wifi":{"psk":"secret123"}}`, `{"pin":"1234"}`, `{"items":[{"password":"x"}]}`} {
		if !containsSecret([]byte(in)) {
			t.Fatal("credential not detected")
		}
	}
	if containsSecret([]byte(`{"wifi":{"connect":"Cafe","psk":""}}`)) {
		t.Fatal("empty placeholder treated as credential")
	}
}
