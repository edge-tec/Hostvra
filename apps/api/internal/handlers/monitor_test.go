package handlers

import (
	"testing"
	"time"
)

func TestParsePSOutput(t *testing.T) {
	sample := `
    1 root                 0.0  0.1  12288 Ss   51-21:55:43 systemd /sbin/init
 2998 mysql               465.2  2.1 262144 Ssl       10:33 mariadbd /usr/sbin/mariadbd
 3001 www-data             4.6  0.4  49152 S         00:21 php php /var/www/mail.mailszo.com/public_html/cron.php
`
	procs := parsePSOutput(sample)
	if len(procs) != 3 {
		t.Fatalf("expected 3 processes, got %d", len(procs))
	}
	if !procs[0].Protected {
		t.Errorf("expected PID 1 systemd to be protected")
	}
	if procs[1].Protected {
		t.Errorf("expected mariadbd not to be marked immutable-protected")
	}
	if procs[1].CPUPercent != 465.2 || procs[1].RSSMB != 256.0 {
		t.Errorf("unexpected mariadbd metrics: cpu=%.1f rss=%.1f", procs[1].CPUPercent, procs[1].RSSMB)
	}
	if procs[2].User != "www-data" || procs[2].Name != "php" {
		t.Errorf("unexpected php process parsed: %+v", procs[2])
	}
}

func TestMonitorSummaryAndDownsample(t *testing.T) {
	now := time.Now().Unix()
	samples := make([]MonitorSample, 200)
	for i := 0; i < 200; i++ {
		samples[i] = MonitorSample{
			Timestamp:   now - int64((200-i)*60),
			TimeLabel:   "12:00",
			CPUPercent:  float64(i % 100),
			Load1m:      float64(i) / 50.0,
			RAMPercent:  25.0,
			DiskPercent: 15.0,
		}
	}
	summary := computeMonitorSummary(samples)
	if summary.PeakCPU != 99.0 {
		t.Errorf("expected PeakCPU 99.0, got %.1f", summary.PeakCPU)
	}
	if summary.CurrentDisk != 15.0 {
		t.Errorf("expected CurrentDisk 15.0, got %.1f", summary.CurrentDisk)
	}

	ds := downsampleMonitorSamples(samples, 50)
	if len(ds) != 50 {
		t.Fatalf("expected 50 downsampled points, got %d", len(ds))
	}
	if ds[0].Timestamp != samples[0].Timestamp || ds[len(ds)-1].Timestamp != samples[len(samples)-1].Timestamp {
		t.Errorf("downsampling should preserve first and last points")
	}
}
