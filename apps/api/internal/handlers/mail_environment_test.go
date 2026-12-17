package handlers

import (
	"os"
	"path/filepath"
	"testing"
)

// Handler tests reconcile mail routes. Keep generated maps off the host.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hostvra-mail-test-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	for _, key := range []string{"POSTFIX_CONFIG_DIR", "DOVECOT_CONFIG_DIR"} {
		path := filepath.Join(dir, key)
		if err := os.Mkdir(path, 0700); err != nil {
			panic(err)
		}
		if err := os.Setenv(key, path); err != nil {
			panic(err)
		}
	}
	if err := os.Unsetenv("DOVECOT_USERS_FILE"); err != nil {
		panic(err)
	}
	m.Run()
}
