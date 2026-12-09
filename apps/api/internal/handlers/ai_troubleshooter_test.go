package handlers

import (
	"strings"
	"testing"
)

func TestDiagnoseLogPatterns(t *testing.T) {
	dkimLog := "421-4.7.30 Your email has been rate limited because DKIM authentication didn't pass. DKIM = did not pass"
	res := diagnoseLogPatterns(dkimLog)
	if len(res) == 0 || res[0].ID != "gmail-dkim" {
		t.Fatalf("expected gmail-dkim finding, got %+v", res)
	}

	vmailLog := "dovecot: imap(a@b.com): Error: stat(/var/mail/vhosts/b.com/a) failed: Permission denied"
	res2 := diagnoseLogPatterns(vmailLog)
	if len(res2) == 0 || res2[0].ID != "vmail-perm" {
		t.Fatalf("expected vmail-perm finding, got %+v", res2)
	}
}

func TestRenderDockerComposeYAML(t *testing.T) {
	tpl := curatedDockerTemplates()[0] // n8n
	yml := renderDockerComposeYAML("my-n8n", tpl, 5679)
	for _, want := range []string{"image: n8nio/n8n:latest", "container_name: hostvra-my-n8n", `"5679:5678"`} {
		if !strings.Contains(yml, want) {
			t.Errorf("expected %q in docker-compose.yml", want)
		}
	}
}
