package applyexec

import "strings"

func setIwdPassphrase(before, secret string) string {
	escaped := strings.NewReplacer("\\", "\\\\", " ", "\\s", "\t", "\\t", "\r", "\\r", "\n", "\\n").Replace(secret)
	var out []string
	security, written := false, false
	for _, line := range strings.Split(strings.TrimSuffix(before, "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			security = trim == "[Security]"
			out = append(out, line)
			if security && !written {
				out = append(out, "Passphrase="+escaped)
				written = true
			}
			continue
		}
		if security {
			key, _, _ := strings.Cut(trim, "=")
			if strings.TrimSpace(key) == "Passphrase" || strings.TrimSpace(key) == "PreSharedKey" {
				continue
			}
		}
		out = append(out, line)
	}
	if !written {
		out = append(out, "[Security]", "Passphrase="+escaped)
	}
	return strings.TrimLeft(strings.Join(out, "\n"), "\n") + "\n"
}
