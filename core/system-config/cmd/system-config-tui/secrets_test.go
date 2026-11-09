package main

import (
	"strings"
	"testing"
)

func TestCredentialFieldsNeverRenderTheirContents(t *testing.T) {
	s := &session{wifiPSK: "wifi-secret-value", btPIN: "654321", pane: 1}
	for _, page := range []pageView{s.networkPage(), s.bluetoothPage()} {
		for i, f := range page.edits {
			if !f.secret {
				continue
			}
			for _, editing := range []bool{false, true} {
				s.field, s.edit, s.buf = i, editing, f.get()
				output := strings.Join(s.pageLines(page, 160), "\n")
				if strings.Contains(output, s.wifiPSK) || strings.Contains(output, s.btPIN) {
					t.Fatal("terminal credential field exposed its contents")
				}
				if !strings.Contains(output, "***") {
					t.Fatal("credential editor is not masked")
				}
			}
		}
	}
}
