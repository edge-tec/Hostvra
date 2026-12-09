package handlers

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseFail2banOutputs(t *testing.T) {
	statusOut := "Status\n" +
		"|- Number of jail:\t5\n" +
		"`- Jail list:\tdovecot, nginx-botsearch, nginx-http-auth, postfix-sasl, sshd\n"

	jails := parseFail2banJailList(statusOut)
	if len(jails) != 5 || jails[0] != "dovecot" || jails[4] != "sshd" {
		t.Fatalf("unexpected jail list: %v", jails)
	}

	detailOut := "Status for the jail: sshd\n" +
		"|- Filter\n" +
		"|  |- Currently failed:\t3\n" +
		"|  |- Total failed:\t42\n" +
		"`- Actions\n" +
		"   |- Currently banned:\t2\n" +
		"   |- Total banned:\t15\n" +
		"   `- Banned IP list:\t84.32.41.86 198.51.100.24\n"

	st := parseFail2banJailDetail("sshd", detailOut)
	if st.CurrentlyFailed != 3 || st.TotalFailed != 42 || st.CurrentlyBanned != 2 || st.TotalBanned != 15 {
		t.Fatalf("unexpected jail counts: %+v", st)
	}
	if len(st.BannedIPs) != 2 || st.BannedIPs[0] != "84.32.41.86" {
		t.Fatalf("unexpected banned IPs: %v", st.BannedIPs)
	}
}

func TestReadLastLinesAndFilter(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "sample.log")
	content := "INFO started\nWARN slow query\nERROR connection refused\nINFO ok\n"
	if err := os.WriteFile(tmp, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	lines, err := readLastLinesFromFile(tmp, 10, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 {
		t.Fatalf("expected 4 lines, got %d", len(lines))
	}

	errs := filterLogLines(lines, "", "error")
	if len(errs) != 1 || errs[0] != "ERROR connection refused" {
		t.Fatalf("unexpected error filter result: %v", errs)
	}
}
