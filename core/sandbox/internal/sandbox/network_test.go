package sandbox

import (
	"strings"
	"testing"
)

func TestNetworkPolicyRejectsImplicitOrUnknownAccess(t *testing.T) {
	for _, s := range []string{"", "all", "internet,", "internet,internet", "host-network"} {
		if _, err := networkPolicy(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"offline", "internet", "local", "host", "internet,local,host"} {
		if _, err := networkPolicy(s); err != nil {
			t.Fatal(err)
		}
	}
}
func TestInternetRulesCoverBothAddressFamilies(t *testing.T) {
	s, err := networkRules("internet")
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"policy drop", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "fc00::/7", "fe80::/10", "ip6 daddr 2000::/3 accept", "10.0.2.2"} {
		if !strings.Contains(s, required) {
			t.Errorf("Internet policy lacks %s", required)
		}
	}
	if strings.Contains(s, "ip6 accept") {
		t.Fatal("blanket IPv6 allowance")
	}
}
