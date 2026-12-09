package handlers

import (
	"path/filepath"
	"testing"
)

func TestBuildRcloneCreateArgsAndEnv(t *testing.T) {
	args, err := buildRcloneCreateArgs("r2main", "r2", "ak123", "sk456", "https://acct.r2.cloudflarestorage.com", "", "", "", "", "")
	if err != nil {
		t.Fatalf("unexpected error for r2: %v", err)
	}
	if len(args) < 6 || args[2] != "r2main" || args[3] != "s3" {
		t.Fatalf("unexpected rclone args: %v", args)
	}

	if _, err := buildRcloneCreateArgs("bad", "unknown", "", "", "", "", "", "", "", ""); err == nil {
		t.Errorf("expected error for unsupported provider")
	}

	remotes := parseRcloneRemotes("r2main:\ngdrive:\n")
	if len(remotes) != 2 || remotes[0] != "r2main" || remotes[1] != "gdrive" {
		t.Fatalf("unexpected parsed remotes: %v", remotes)
	}

	envFile := filepath.Join(t.TempDir(), "backup.env")
	if err := writeBackupEnv(envFile, "r2main:hostvra-backups", 14); err != nil {
		t.Fatal(err)
	}
	remote, ret := readBackupEnv(envFile)
	if remote != "r2main:hostvra-backups" || ret != 14 {
		t.Fatalf("unexpected env values: remote=%q ret=%d", remote, ret)
	}
}
