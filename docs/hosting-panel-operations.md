# Hostvra hosting panel verification

## Local scope

The admin dashboard reads `GET /api/v1/dashboard/operations` once a minute while visible. The route requires an administrator with an organization. It returns aggregate figures for that organization. An unavailable section means the corresponding store read failed. No certificates, backups or scans recorded is a different result.

- Website certificates count failures and expirations together. The warning window ends 30 days from the server check, inclusive. Records with no website ID are excluded. This reads inventory and does not probe the certificate currently served by a domain.
- Backup history covers standard snapshots. The latest completed snapshot excludes known corruption. Creation time is used if completion time is missing. The verification label comes from recorded integrity checks. The 24-hour warning is a display threshold. A recent snapshot for one site does not establish coverage for all sites. Incremental repositories require separate review.
- The latest scan can cover a single path or website. Check the scope and date before interpreting the infected file count.
- Panel Diagnostics retains the admin POST route `/api/v1/system/fix`. It checks directory presence and runs the detected web server syntax test. Inspect the nested result and log lines. It no longer changes directory modes or deletes temporary locks.
- The public status page checks API response, plan store lookup, payment network registry lookup and renewal worker initialization. Payment processing, transaction settlement and successful worker runs require separate tests.

## Staging acceptance checklist

Use an isolated Linux installation, disposable accounts and test domains. Keep an independent data and configuration backup. Record the deployed commit, service versions and test timestamps.

1. **Access and isolation** — Sign in as an administrator and a customer in separate browser profiles. Verify the operations report is admin-only. Compare two organizations with different inventories. Verify the customer portal, account limits and audit records.
2. **Website lifecycle** — Create a site, add a subdomain, select a PHP runtime, deploy a sample page, create a database and connect with a scoped database user. Verify DNS, redirects and the certificate served over HTTPS. Test renewal through the staging certificate authority.
3. **Mail** — Provision a mailbox and alias, send and receive test messages, and check delivery logs and mailbox quota enforcement.
4. **Recovery** — Back up a test site and database to a separate destination. Run integrity verification and restore to an isolated location. Compare file hashes and database row counts. Record actual restore time and the oldest missing change.
5. **Billing** — Use sandbox payments for signup, coupon, invoice, duplicate callback, renewal, cancellation and refund. Verify one service per paid order. Check failed payment handling and account reactivation.
6. **Monitoring** — Compare the three dashboard cards with their source pages. Check no-data, expired, failed and unverified cases. Simulate an unavailable status API in staging. Confirm stale success disappears. Verify an actual alert reaches the on-call destination.
7. **Release and rollback** — Check a versioned release, a commit-only response and an offline check. Rehearse rollback with compatible database schema and configuration. Compare the running build against the intended commit and repeat customer smoke tests.
8. **Capacity** — Test realistic simultaneous tenants, database load and overlapping backup jobs. Agree on acceptable latency, error rate, resource limits and recovery objectives before production rollout.

These steps describe staging work still to be verified. Local tests do not establish live service availability or recovery guarantees.
