package handlers

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"hostvra/api/internal/store"
)

func TestOperationsCertificates(t *testing.T) {
	now := time.Now()
	id := uuid.New()
	got := summarizeCertificates([]*store.SSLCertificate{
		{WebsiteID: id, ExpiresAt: now},
		{WebsiteID: id, ExpiresAt: now.Add(720 * time.Hour)},
		{WebsiteID: id, ExpiresAt: now.Add(721 * time.Hour)},
		{WebsiteID: id, Status: "failed"},
		{WebsiteID: id},
		{WebsiteID: uuid.Nil, Status: "failed"},
	}, now)
	if got != (certificateSummary{Total: 5, Critical: 2, Expiring: 1, Unknown: 1}) {
		t.Fatal(got)
	}
}

func TestOperationsBackups(t *testing.T) {
	now := time.Now()
	org := uuid.New()
	got := summarizeBackups([]*store.BackupSnapshotRecord{
		{OrganizationID: org, Status: "completed", CreatedAt: now, IntegrityStatus: "verified"},
		{OrganizationID: org, Status: "completed", CreatedAt: now.Add(-time.Hour)},
		{OrganizationID: org, Status: "completed", CreatedAt: now.Add(time.Hour), IntegrityStatus: "corrupted"},
		{OrganizationID: org, Status: "failed"},
		{OrganizationID: uuid.New(), Status: "completed", CreatedAt: now.Add(time.Hour)},
	}, org)
	if got.Failed != 1 || got.Corrupt != 1 || !got.Verified || got.LastCompleted == nil || !got.LastCompleted.Equal(now) {
		t.Fatal(got)
	}
}

func TestOperationsRejectsUnscopedRequest(t *testing.T) {
	w := httptest.NewRecorder()
	new(DashboardHandler).Operations(w, httptest.NewRequest("GET", "/dashboard/operations", nil))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestDiagnosticsReadOnly(t *testing.T) {
	dir := t.TempDir()
	before, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{"/usr/bin/true", "/usr/bin/false", ""} {
		result := runDiagnostics(context.Background(), []string{dir}, func(string) (string, error) {
			if bin == "" {
				return "", os.ErrNotExist
			}
			return bin, nil
		})
		if result.Success != (bin == "/usr/bin/true") {
			t.Fatal(result)
		}
	}
	after, err := os.Stat(dir)
	if err != nil || after.Mode() != before.Mode() {
		t.Fatal("permissions changed")
	}
}
