package handlers

import (
	"strings"
	"testing"
)

func TestSSHDConfigParsingAndRendering(t *testing.T) {
	state := SSHConfigState{Port: 22, PermitRootLogin: "yes", PasswordAuthentication: true, PubkeyAuthentication: true, MaxAuthTries: 6}
	conf := renderSSHDHardeningConf(2222, "prohibit-password", false, true, 3)
	applySSHDConfigLines(&state, conf)

	if state.Port != 2222 || state.PermitRootLogin != "prohibit-password" || state.PasswordAuthentication != false || state.MaxAuthTries != 3 {
		t.Fatalf("unexpected parsed sshd state: %+v", state)
	}
}

func TestSSHKeyValidationAndWebRootGuard(t *testing.T) {
	valid := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl admin@hostvra"
	if !isValidSSHPublicKey(valid) {
		t.Errorf("expected valid ed25519 key to pass")
	}
	if isValidSSHPublicKey("invalid-key-format") || isValidSSHPublicKey("ssh-ed25519 short") {
		t.Errorf("expected invalid keys to be rejected")
	}
	if !isSafeWebRootFile("/var/www", "/var/www/onlyflrt.net/public_html/wp-config.php") {
		t.Errorf("expected /var/www file to be allowed")
	}
	if isSafeWebRootFile("/var/www", "/etc/passwd") || isSafeWebRootFile("/var/www", "/var/www/../etc/shadow") {
		t.Errorf("expected path outside /var/www to be rejected")
	}
	if !strings.Contains(renderSSHDHardeningConf(22, "yes", true, true, 4), "Port 22") {
		t.Errorf("expected Port 22 in rendered sshd config")
	}
}
