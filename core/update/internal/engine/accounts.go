package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var accountFiles = []string{"passwd", "shadow", "group", "gshadow"}

func accountNames(text string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if line != "" {
			m[strings.SplitN(line, ":", 2)[0]] = line
		}
	}
	return m
}

// mergeAccountRecords preserves current credentials and deliberate deletions;
// additions are only service records explicitly introduced during construction.
func mergeAccountRecords(name, current, additions string) (string, error) {
	names := accountNames(current)
	ids := map[string]string{}
	numeric := name == "passwd" || name == "group"
	if numeric {
		for user, line := range names {
			fields := strings.Split(line, ":")
			if len(fields) < 3 {
				return "", fmt.Errorf("malformed %s account %s", name, user)
			}
			ids[fields[2]] = user
		}
	}
	result := current
	if result != "" && !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	for _, line := range strings.Split(strings.TrimSpace(additions), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, ":")
		user := fields[0]
		if user == "" {
			return "", fmt.Errorf("empty %s account name", name)
		}
		if numeric {
			if len(fields) < 3 {
				return "", fmt.Errorf("malformed %s account %s", name, user)
			}
			if _, err := strconv.ParseUint(fields[2], 10, 32); err != nil {
				return "", err
			}
			if old := names[user]; old != "" && strings.Split(old, ":")[2] != fields[2] {
				return "", fmt.Errorf("selected service %s conflicts with current %s identity", user, name)
			}
			if owner := ids[fields[2]]; names[user] == "" && owner != "" && owner != user {
				return "", fmt.Errorf("selected service %s conflicts with current %s numeric ID", user, name)
			}
			ids[fields[2]] = user
		}
		if names[user] == "" {
			result += line + "\n"
			names[user] = line
		}
	}
	return result, nil
}

func seedAccountFiles(currentDir, selectedAdditions, work string) error {
	for _, name := range accountFiles {
		current, err := os.ReadFile(filepath.Join(currentDir, name))
		if err != nil {
			return err
		}
		info, err := os.Stat(filepath.Join(currentDir, name))
		if err != nil {
			return err
		}
		if err = durableWrite(filepath.Join(work, "account-baseline", name), current, info.Mode().Perm()); err != nil {
			return err
		}
		var additions []byte
		if selectedAdditions != "" {
			additions, err = os.ReadFile(filepath.Join(selectedAdditions, name))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		merged, err := mergeAccountRecords(name, string(current), string(additions))
		if err != nil {
			return err
		}
		if err = durableWrite(filepath.Join(work, "accounts", name), []byte(merged), info.Mode().Perm()); err != nil {
			return err
		}
	}
	for _, name := range []string{"subuid", "subgid"} {
		if exists(filepath.Join(currentDir, name)) {
			if err := copyFile(filepath.Join(currentDir, name), filepath.Join(work, "accounts", name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeAccountAdditions(baseline, candidate, destination string) error {
	for _, name := range accountFiles {
		old, err := os.ReadFile(filepath.Join(baseline, name))
		if err != nil {
			return err
		}
		full, err := os.ReadFile(filepath.Join(candidate, name))
		if err != nil {
			return err
		}
		names := accountNames(string(old))
		var additions strings.Builder
		for _, line := range strings.Split(strings.TrimSuffix(string(full), "\n"), "\n") {
			if line != "" && names[strings.SplitN(line, ":", 2)[0]] == "" {
				additions.WriteString(line + "\n")
			}
		}
		if _, err = mergeAccountRecords(name, string(old), additions.String()); err != nil {
			return err
		}
		if err = durableWrite(filepath.Join(destination, name), []byte(additions.String()), 0600); err != nil {
			return err
		}
	}
	return nil
}
