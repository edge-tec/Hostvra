package handlers

import (
	"context"
	"github.com/google/uuid"
	"hostvra/api/internal/auth"
	"hostvra/api/internal/response"
	"hostvra/api/internal/store"
	"net/http"
	"time"
)

type certificateSummary struct {
	Total    int `json:"total"`
	Critical int `json:"critical"`
	Expiring int `json:"expiring"`
	Unknown  int `json:"unknown"`
}

func summarizeCertificates(certs []*store.SSLCertificate, now time.Time) certificateSummary {
	var s certificateSummary
	for _, c := range certs {
		if c == nil || c.WebsiteID == uuid.Nil {
			continue
		}
		s.Total++
		switch {
		case c.Status == "failed" || c.Status == "expired":
			s.Critical++
		case c.ExpiresAt.IsZero():
			s.Unknown++
		case !c.ExpiresAt.After(now):
			s.Critical++
		case !c.ExpiresAt.After(now.Add(30 * 24 * time.Hour)):
			s.Expiring++
		}
	}
	return s
}

type backupSummary struct {
	LastCompleted *time.Time `json:"last_completed"`
	Failed        int        `json:"failed"`
	Corrupt       int        `json:"corrupt"`
	Verified      bool       `json:"verified"`
}

func summarizeBackups(rows []*store.BackupSnapshotRecord, org uuid.UUID) backupSummary {
	var s backupSummary
	for _, row := range rows {
		if row == nil || row.OrganizationID != org {
			continue
		}
		if row.IntegrityStatus == "corrupted" {
			s.Corrupt++
			continue
		}
		if row.Status == "failed" {
			s.Failed++
			continue
		}
		if row.Status != "completed" {
			continue
		}
		at := row.CompletedAt
		if at == nil {
			at = &row.CreatedAt
		}
		if !at.IsZero() && (s.LastCompleted == nil || at.After(*s.LastCompleted)) {
			s.LastCompleted = at
			s.Verified = row.IntegrityStatus == "verified"
		}
	}
	return s
}

// Operations is mounted behind RequireAdmin. Never query an unscoped store.
func (h *DashboardHandler) Operations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.GetClaims(ctx)
	if !ok || claims == nil || claims.OrganizationID == uuid.Nil {
		response.Error(w, http.StatusForbidden, "ORG_REQUIRED", "Select an organization", nil, "")
		return
	}
	org := claims.OrganizationID
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	now := time.Now().UTC()
	data := map[string]any{"checked_at": now}
	if certs, err := h.store.ListSSLCertificates(ctx, org); err == nil {
		data["ssl"] = summarizeCertificates(certs, now)
	}
	if backups, err := h.store.ListBackupSnapshots(ctx, org, nil); err == nil {
		data["backups"] = summarizeBackups(backups, org)
	}
	if scans, _, err := h.store.ListSecurityScans(ctx, org, 1, 0); err == nil {
		data["scan"] = map[string]any{"status": "none"}
		if len(scans) > 0 && scans[0] != nil && scans[0].OrganizationID == org {
			scan := scans[0]
			data["scan"] = map[string]any{"status": scan.Status, "infected": scan.InfectedFiles, "completed": scan.CompletedAt}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, http.StatusOK, data, nil)
}
