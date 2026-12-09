package handlers

import (
	"strings"
	"testing"
)

func TestParseSupervisorStatus(t *testing.T) {
	out := `
mailszo-cron                     RUNNING   pid 2998293, uptime 1:24:10
laravel-worker:laravel-worker_00 STOPPED   Dec 09 05:12 PM
node-api                         FATAL     Exited too quickly (process log may have details)
`
	progs := parseSupervisorStatus(out)
	if len(progs) != 3 {
		t.Fatalf("expected 3 programs, got %d", len(progs))
	}
	if progs[0].Name != "mailszo-cron" || progs[0].State != "RUNNING" || progs[0].PID != 2998293 || progs[0].Uptime != "1:24:10" {
		t.Fatalf("unexpected running program parsed: %+v", progs[0])
	}
	if progs[1].State != "STOPPED" || progs[2].State != "FATAL" {
		t.Fatalf("unexpected stopped/fatal states: %+v %+v", progs[1], progs[2])
	}
}

func TestRenderSupervisorConf(t *testing.T) {
	conf := renderSupervisorConf("laravel-queue", "php artisan queue:work --sleep=3", "/var/www/app", "www-data", 2, true, true, "/var/log/supervisor/laravel-queue.log")
	for _, want := range []string{
		"[program:laravel-queue]",
		"command=php artisan queue:work --sleep=3",
		"directory=/var/www/app",
		"user=www-data",
		"numprocs=2",
		"stopasgroup=true",
		"stdout_logfile=/var/log/supervisor/laravel-queue.log",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("rendered supervisor conf missing %q", want)
		}
	}
}
