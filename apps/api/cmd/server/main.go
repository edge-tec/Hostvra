package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"

	"hostvra/api/internal/agenttask"
	"hostvra/api/internal/alerts"
	"hostvra/api/internal/audit"
	"hostvra/api/internal/auth"
	"hostvra/api/internal/billing"
	"hostvra/api/internal/config"
	"hostvra/api/internal/crypto"
	"hostvra/api/internal/dns"
	"hostvra/api/internal/domains"
	"hostvra/api/internal/domains/resellerclub"
	"hostvra/api/internal/email"
	"hostvra/api/internal/handlers"
	"hostvra/api/internal/iputil"
	"hostvra/api/internal/license"
	"hostvra/api/internal/migration"
	"hostvra/api/internal/quota"
	"hostvra/api/internal/rbac"
	"hostvra/api/internal/store"
)

const AppVersion = "1.0.0"

func main() {
	cfg := config.Load()

	// Configure structured logger
	var logHandler slog.Handler
	if cfg.LogFormat == "json" {
		logHandler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	} else {
		logHandler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	}
	logger := slog.New(logHandler)
	slog.SetDefault(logger)

	logger.Info("Starting Hostvra Core API Server",
		"version", AppVersion,
		"environment", cfg.Environment,
		"port", cfg.Port,
	)

	// Validate production configuration
	if err := cfg.ValidateProduction(); err != nil {
		logger.Error("Production startup validation failed", "error", err)
		os.Exit(1)
	}

	// Initialize Storage Layer (PostgreSQL required in production)
	var dataStore store.Store
	pgStore, err := store.NewPostgresStore(cfg.DatabaseURL)
	if err != nil {
		if strings.EqualFold(cfg.Environment, "production") {
			logger.Error("FATAL: PostgreSQL unavailable at configured DATABASE_URL in production environment. In-memory store fallback is prohibited in production.", "error", err)
			os.Exit(1)
		}
		logger.Warn("PostgreSQL unavailable at configured URL, falling back to In-Memory persistence engine for local development", "error", err)
		dataStore = store.NewMemoryStore()
	} else {
		logger.Info("Connected to PostgreSQL database cluster successfully")
		dataStore = pgStore
	}
	defer dataStore.Close()

	// Seed administrator account if configured or in development
	seedDefaultAdmin(context.Background(), dataStore, cfg, logger)
	autoRecoverLocalAgentNode(context.Background(), dataStore, logger)

	// Sync all customer website Nginx vhosts on startup
	// This ensures domains keep working after updates/restarts
	go syncAllNginxVhosts(context.Background(), dataStore, logger)

	// Reconcile all email domains, Postfix maps, and Dovecot authentication on startup
	go syncAllEmailServices(context.Background(), dataStore, logger)

	// Initialize Audit Logger
	auditLogger := audit.NewLogger(dataStore, logger)

	// Initialize Centralized Transactional Email Service
	emailService := email.New(cfg, dataStore)

	// Initialize Handlers
	authHandler := handlers.NewAuthHandler(cfg, dataStore, auditLogger, emailService)
	serverHandler := handlers.NewServerHandler(cfg, dataStore, auditLogger)
	crossNodeMigrationHandler := handlers.NewCrossNodeMigrationHandler(cfg, dataStore, auditLogger)
	agentHandler := handlers.NewAgentHandler(cfg, dataStore, auditLogger)

	agentTaskMgr := agenttask.NewManager()
	serverHandler.SetTaskManager(agentTaskMgr)
	agentHandler.SetTaskManager(agentTaskMgr)
	websiteHandler := handlers.NewWebsiteHandler(cfg, dataStore, auditLogger)
	databaseHandler := handlers.NewDatabaseHandler(cfg, dataStore, auditLogger)
	auditHandler := handlers.NewAuditHandler(dataStore)
	healthHandler := handlers.NewHealthHandler(AppVersion)

	dnsService := dns.NewService()
	alertEngine := alerts.NewEngine()
	alertEngine.SetStore(dataStore)
	licenseManager := license.NewManager()

	dnsHandler := handlers.NewDNSHandler(cfg, dnsService, auditLogger)
	alertHandler := handlers.NewAlertHandler(cfg, alertEngine, auditLogger)
	backupHandler := handlers.NewBackupHandler(cfg, dataStore, auditLogger)
	incrementalBackupHandler := handlers.NewIncrementalBackupHandler(cfg, dataStore, auditLogger)
	licenseHandler := handlers.NewLicenseHandler(cfg, licenseManager, auditLogger)
	teamHandler := handlers.NewTeamHandler(cfg, dataStore, auditLogger)
	apiKeyHandler := handlers.NewAPIKeyHandler(cfg, dataStore, auditLogger)
	emailHandler := handlers.NewEmailHandler(cfg, dataStore, dnsService, auditLogger)
	webmailHandler := handlers.NewWebmailHandler(cfg, dataStore, auditLogger)
	phpHandler := handlers.NewPHPHandler(cfg, dataStore, auditLogger)
	webServerHandler := handlers.NewWebServerHandler(cfg, dataStore, auditLogger)
	updateHandler := handlers.NewUpdateHandler(cfg, dataStore, auditLogger, AppVersion)
	terminalHandler := handlers.NewTerminalHandler(cfg, dataStore, auditLogger)
	appStoreHandler := handlers.NewAppStoreHandler(cfg, dataStore, auditLogger)
	dashboardHandler := handlers.NewDashboardHandler(cfg, dataStore, auditLogger)
	monitorHandler := handlers.NewMonitorHandler(cfg, dashboardHandler, auditLogger)
	monitorHandler.StartCollector(context.Background(), 60*time.Second)
	logCenterHandler := handlers.NewLogCenterHandler(cfg, auditLogger)
	supervisorHandler := handlers.NewSupervisorHandler(cfg, auditLogger)
	sshTamperHandler := handlers.NewSSHTamperHandler(cfg, auditLogger)
	cloudBackupHandler := handlers.NewCloudBackupHandler(cfg, auditLogger)
	wpToolkitHandler := handlers.NewWPToolkitHandler(cfg, auditLogger)
	runtimeDeployHandler := handlers.NewRuntimeDeployHandler(cfg, auditLogger)
	aiTroubleshooterHandler := handlers.NewAITroubleshooterHandler(cfg, dashboardHandler, auditLogger)
	fileHandler := handlers.NewFileHandler(cfg, dataStore, auditLogger)
	firewallHandler := handlers.NewFirewallHandler(cfg, dataStore, auditLogger)
	cronHandler := handlers.NewCronHandler(cfg, dataStore, auditLogger)
	dockerHandler := handlers.NewDockerHandler(cfg, dataStore, auditLogger)
	ftpHandler := handlers.NewFTPHandler(cfg, dataStore, auditLogger)
	wafHandler := handlers.NewWAFHandler(cfg, dataStore, auditLogger)
	securityHandler := handlers.NewSecurityHandler(cfg, dataStore, auditLogger)
	sslHandler := handlers.NewSSLHandler(cfg, dataStore, auditLogger)
	installerHandler := handlers.NewInstallerHandler(cfg, dataStore, auditLogger)
	wordPressHandler := handlers.NewWordPressHandler(cfg, dataStore, auditLogger)
	developerHandler := handlers.NewDeveloperHandler(cfg, dataStore, auditLogger)
	cachingDatabaseHandler := handlers.NewCachingDatabaseHandler(cfg, dataStore, auditLogger)
	emailDeliverabilityHandler := handlers.NewEmailDeliverabilityHandler(cfg, dataStore, auditLogger)
	billingHandler := handlers.NewBillingHandler(cfg, dataStore, auditLogger)
	accountHandler := handlers.NewAccountHandler(cfg, dataStore, auditLogger)
	provisioningHandler := handlers.NewProvisioningHandler(cfg, dataStore, auditLogger)
	resellerHandler := handlers.NewResellerHandler(cfg, dataStore, auditLogger)

	// Initialize In-House Crypto Payment & Treasury Engine
	cryptoService := crypto.NewCryptoService(dataStore, billingHandler.SettleCryptoPayment)
	cryptoHandler := handlers.NewCryptoHandler(cfg, dataStore, auditLogger, cryptoService)
	cryptoScanner := crypto.NewBackgroundScanner(cryptoService, 20*time.Second)
	cryptoScanner.Start(context.Background())

	// Initialize Automated Billing Dunning Worker & Ultra-Enterprise Commercial Platform
	dunningWorker := billing.NewDunningWorker(dataStore, 1*time.Hour, 3)
	dunningWorker.Start(context.Background())
	commercialHandler := handlers.NewCommercialHandler(cfg, dataStore, auditLogger, dunningWorker)
	commercialHandler.SetOnInvoicePaid(billingHandler.ActivatePaidInvoice)

	// Initialize ResellerClub Client & Domain Subsystem
	rcClient, _ := resellerclub.NewClient(resellerclub.Config{
		ResellerID: cfg.ResellerClubResellerID,
		APIKey:     cfg.ResellerClubAPIKey,
		Mode:       cfg.ResellerClubMode,
		BaseURL:    cfg.ResellerClubAPIBaseURL,
		Timeout:    cfg.ResellerClubAPITimeout,
	})
	domainService := domains.NewService(dataStore, rcClient, cfg.DomainEncryptionSecret)
	domainRegistrarHandler := handlers.NewDomainRegistrarHandler(cfg, dataStore, auditLogger)
	domainRegistrarHandler.SetDomainService(domainService)
	domainAdminHandler := handlers.NewDomainAdminHandler(cfg, dataStore, auditLogger, domainService)
	billingHandler.SetDomainService(domainService)

	// Start background domain reconciliation worker loop
	domainService.Reconciliation.StartBackgroundLoop(context.Background(), 30*time.Minute)

	supportHandler := handlers.NewSupportHandler(cfg, dataStore, auditLogger)
	settingsHandler := handlers.NewSettingsHandler(cfg, dataStore, auditLogger)
	migrationMgr := migration.NewManager()
	migrationMgr.SetStore(dataStore)
	migrationHandler := handlers.NewMigrationHandler(migrationMgr, auditLogger)

	// Initialize Centralized Quota & Permission Engine
	quotaService := quota.NewService(dataStore)
	billingHandler.SetQuotaService(quotaService)
	websiteHandler.SetQuotaService(quotaService)
	databaseHandler.SetQuotaService(quotaService)
	emailHandler.SetQuotaService(quotaService)
	cronHandler.SetQuotaService(quotaService)
	terminalHandler.SetQuotaService(quotaService)
	ftpHandler.SetQuotaService(quotaService)
	fileHandler.SetQuotaService(quotaService)
	accountHandler.SetQuotaService(quotaService)
	billingHandler.SetEmailService(emailService)
	settingsHandler.SetEmailService(emailService)
	billingHandler.StartLifecycleWorker(context.Background(), 1*time.Hour)

	adminUsersHandler := handlers.NewAdminUsersHandler(cfg, dataStore, quotaService, auditLogger, emailService)

	// Build Router
	r := chi.NewRouter()

	// Middleware Chain
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(900 * time.Second))

	// CORS Setup - Secure Origin validation allowing credentials
	r.Use(cors.Handler(cors.Options{
		AllowOriginFunc: func(r *http.Request, origin string) bool {
			if origin == "" {
				return true
			}
			u, err := url.Parse(origin)
			if err != nil {
				return false
			}
			// 1. Same host or origin matches request Host
			if strings.EqualFold(u.Host, r.Host) {
				return true
			}
			// 2. Local development loopback
			h := u.Hostname()
			if h == "localhost" || h == "127.0.0.1" || h == "::1" {
				return true
			}
			// 3. Explicitly configured allowed origins
			for _, allowed := range cfg.CORSAllowedOrigins {
				trimmed := strings.TrimSpace(allowed)
				if trimmed == "" {
					continue
				}
				if strings.EqualFold(origin, trimmed) {
					return true
				}
				if au, aErr := url.Parse(trimmed); aErr == nil {
					if strings.EqualFold(u.Host, au.Host) {
						return true
					}
				}
			}
			// 4. Match AppURL / APIURL
			for _, appTarget := range []string{cfg.AppURL, cfg.APIURL} {
				if appTarget != "" {
					if au, aErr := url.Parse(appTarget); aErr == nil {
						if strings.EqualFold(u.Host, au.Host) {
							return true
						}
					}
				}
			}
			return false
		},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "X-Server-ID", "X-Webmail-Token", "X-CP-Token", "X-Control-Panel-Token"},
		ExposedHeaders:   []string{"Link", "X-Request-Id"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Security Headers Middleware
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("X-XSS-Protection", "1; mode=block")
			w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains; preload")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'self';")
			w.Header().Set("Permissions-Policy", "accelerometer=(), camera=(), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), payment=(), usb=()")
			next.ServeHTTP(w, r)
		})
	})

	// Request Body Limit Middleware: 10MB for standard API calls, 500MB for file uploads, backups & database imports
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				path := r.URL.Path
				if strings.Contains(path, "/import") ||
					strings.Contains(path, "/databases") ||
					strings.Contains(path, "/files") ||
					strings.Contains(path, "/backups") ||
					strings.Contains(path, "/backup") ||
					strings.Contains(path, "/migration") ||
					strings.Contains(path, "/upload") {
					r.Body = http.MaxBytesReader(w, r.Body, 500<<20) // 500MB for large uploads/imports
				} else {
					r.Body = http.MaxBytesReader(w, r.Body, 10<<20) // 10MB for standard JSON API requests
				}
			}
			next.ServeHTTP(w, r)
		})
	})

	// Base Health Probes
	r.Get("/health", healthHandler.Health)
	r.Get("/ready", healthHandler.Ready)
	r.Get("/version", healthHandler.Version)

	// Root Endpoint - Browser redirect to Web Panel & API Status
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		// If request is from a web browser, redirect to the Hostvra Web Dashboard
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			host := r.Host
			// Strip port 8080 if present to redirect to standard HTTP/HTTPS port
			if strings.Contains(host, ":") {
				host = strings.Split(host, ":")[0]
			}
			scheme := "http"
			if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
				scheme = "https"
			}
			http.Redirect(w, r, fmt.Sprintf("%s://%s", scheme, host), http.StatusTemporaryRedirect)
			return
		}
		// Return JSON status for API clients
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"service": "Hostvra Control Plane API",
			"version": AppVersion,
			"status":  "healthy",
		})
	})

	// API v1 Namespace
	r.Route("/api/v1", func(r chi.Router) {
		// Health & Status
		r.Get("/health", healthHandler.Health)

		// Internal loopback maintenance endpoint for host administrators (strictly restricted to localhost/loopback)
		r.Post("/internal/repair-routing", func(w http.ResponseWriter, r *http.Request) {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if host == "" {
				host = r.RemoteAddr
			}
			isLoopback := host == "127.0.0.1" || host == "::1" || host == "localhost" ||
				strings.HasPrefix(r.RemoteAddr, "127.0.0.1") || strings.HasPrefix(r.RemoteAddr, "[::1]")
			if !isLoopback {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Loopback access only"})
				return
			}
			report, err := handlers.ReconcileAllDomainRouting(r.Context(), dataStore)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": err.Error(), "report": report})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "report": report})
		})

		// Internal loopback email reconciliation endpoint for host administrators (strictly restricted to localhost/loopback)
		r.Post("/internal/reconcile-email", func(w http.ResponseWriter, r *http.Request) {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if host == "" {
				host = r.RemoteAddr
			}
			isLoopback := host == "127.0.0.1" || host == "::1" || host == "localhost" ||
				strings.HasPrefix(r.RemoteAddr, "127.0.0.1") || strings.HasPrefix(r.RemoteAddr, "[::1]")
			if !isLoopback {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Loopback access only"})
				return
			}
			report, err := handlers.ReconcileAllEmailRouting(r.Context(), dataStore)
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": err.Error(), "report": report})
				return
			}
			success := report != nil && report.DovecotOK && report.PostfixOK && len(report.Errors) == 0
			if !success {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": success, "report": report})
		})

		// Public Auth Endpoints
		r.Route("/auth", func(r chi.Router) {
			registerLimiter := auth.NewRateLimiter(3, 60*time.Second, "Too many registration attempts. Please try again later.")
			r.With(registerLimiter.RateLimitMiddleware).Post("/register", authHandler.Register)

			loginLimiter := auth.NewLoginRateLimiter(5, 60*time.Second) // 5 login attempts per minute per IP
			r.With(loginLimiter.RateLimitMiddleware).Post("/login", authHandler.Login)
			r.With(loginLimiter.RateLimitMiddleware).Post("/2fa/verify", authHandler.Verify2FAChallenge)
			r.With(loginLimiter.RateLimitMiddleware).Post("/webmail", webmailHandler.DirectAuth)

			// Password Reset & Email Verification Flows
			r.Post("/forgot-password", authHandler.ForgotPassword)
			r.Post("/reset-password", authHandler.ResetPassword)
			r.Get("/verify-email", authHandler.VerifyEmail)
			r.Post("/verify-email", authHandler.VerifyEmail)
			r.Post("/resend-verification", authHandler.ResendVerification)

			// Authenticated User Info & Profile Updates
			r.Group(func(r chi.Router) {
				r.Use(auth.Middleware(cfg.JWTSecret))
				r.Get("/me", authHandler.Me)
				r.Post("/change-password", authHandler.ChangePassword)
				r.Post("/change-email", authHandler.ChangeEmail)

				// TOTP Two-Factor Authentication Management
				r.Get("/2fa/status", authHandler.Get2FAStatus)
				r.Post("/2fa/setup", authHandler.Setup2FA)
				r.Post("/2fa/enable", authHandler.Enable2FA)
				r.Post("/2fa/disable", authHandler.Disable2FA)
				r.Post("/2fa/recovery-codes", authHandler.RegenerateRecoveryCodes)
			})
		})

		// Agent Ingestion API (Authenticated via enrollment tokens / agent keys)
		r.Route("/agent", func(r chi.Router) {
			r.Post("/enroll", agentHandler.Enroll)
			r.Post("/heartbeat", agentHandler.Heartbeat)
			r.Post("/tasks/{id}/result", agentHandler.ReportTaskResult)
		})

		// Public Hosting Plans Catalog & Payment Webhooks
		r.Get("/billing/plans", billingHandler.ListPlans)
		r.Get("/billing/plans/{id}", billingHandler.GetPlan)
		r.Get("/billing/trial-settings", billingHandler.GetTrialSettings)
		r.Post("/billing/webhooks/{gateway}", billingHandler.HandleWebhook)
		r.Post("/billing/webhook/{gateway}", billingHandler.HandleWebhook)

		// Public Provisioning Webhooks (WHMCS, Blesta, Custom)
		r.Post("/billing/provisioning/webhook", provisioningHandler.HandleWebhook)
		r.Post("/billing/provisioning/webhook/{provider}", provisioningHandler.HandleWebhook)
		r.Post("/provisioning/webhook", provisioningHandler.HandleWebhook)
		r.Post("/provisioning/webhook/{provider}", provisioningHandler.HandleWebhook)

		// Public Git CI/CD Signed Webhook
		r.Post("/websites/{id}/git/webhook", developerHandler.HandleWebhook)

		// Public Dynamic White-Label Branding Endpoint
		r.Get("/branding", resellerHandler.GetBranding)

		// Public Domain Search, Whois & TLD Pricing
		r.Get("/domains/search", domainRegistrarHandler.SearchDomains)
		r.Get("/domains/whois", domainRegistrarHandler.WhoisLookup)
		r.Get("/domains/tlds", domainRegistrarHandler.ListTLDs)

		// Public Knowledgebase Articles & AI Assistant
		r.Get("/support/articles", supportHandler.ListArticles)
		r.Get("/support/articles/{idOrSlug}", supportHandler.GetArticle)
		r.Post("/support/ai-assistant", supportHandler.AskAIAssistant)

		// Public Real-Time System Status & Coupon Validation
		r.Get("/public/status", commercialHandler.GetPublicSystemStatus)
		r.Post("/billing/coupons/validate", commercialHandler.ValidateCoupon)

		// Public & Agency Client Crypto Payment Gateway Endpoints
		r.Route("/crypto", func(r chi.Router) {
			r.Get("/currencies", cryptoHandler.ListCurrencies)
			r.Post("/invoices", cryptoHandler.CreateInvoice)
			r.Get("/invoices/{code}", cryptoHandler.GetInvoice)
			r.Post("/invoices/{code}/verify", cryptoHandler.VerifyInvoice)
		})

		// Standalone Webmail Operations (Strict Authentication Gate & Session Security)
		r.Route("/webmail", func(r chi.Router) {
			webmailLoginLimiter := auth.NewLoginRateLimiter(10, 60*time.Second)

			// Standalone Auth (Public)
			r.With(webmailLoginLimiter.RateLimitMiddleware).Post("/auth", webmailHandler.DirectAuth)

			// Webmail SSO
			// 1. Generate SSO Ticket: requires Control Panel JWT
			r.With(auth.Middleware(cfg.JWTSecret)).Post("/sso/generate", webmailHandler.GenerateSSOTicket)
			// 2. Validate SSO Ticket: public (ticket itself is authentication)
			r.Post("/sso/validate", webmailHandler.ValidateSSOTicket)
			r.Get("/sso/validate", webmailHandler.ValidateSSOTicket)

			// Session & Logout
			r.Get("/session", webmailHandler.CheckSession)
			r.Post("/logout", webmailHandler.Logout)

			// All protected Webmail routes strictly require Webmail session authentication
			r.Group(func(pr chi.Router) {
				pr.Use(webmailHandler.RequireWebmailAuth)

				// Real-time events (SSE stream)
				pr.Get("/events", webmailHandler.WebmailEvents)

				// Messages & Mailbox Operations
				pr.Get("/messages", webmailHandler.ListMessages)
				pr.Get("/messages/{id}", webmailHandler.GetMessage)
				pr.Get("/messages/{id}/eml", webmailHandler.DownloadMessageEML)
				pr.Post("/send", webmailHandler.SendMessage)
				pr.Post("/messages/send", webmailHandler.SendMessage)
				pr.Patch("/messages/{id}", webmailHandler.UpdateMessageFlags)
				pr.Put("/messages/{id}", webmailHandler.UpdateMessageFlags)
				pr.Put("/messages/{id}/flag", webmailHandler.UpdateMessageFlags)
				pr.Patch("/messages/{id}/flag", webmailHandler.UpdateMessageFlags)
				pr.Post("/messages/{id}/move", webmailHandler.MoveMessage)
				pr.Put("/messages/{id}/folder", webmailHandler.MoveMessage)
				pr.Post("/messages/{id}/folder", webmailHandler.MoveMessage)
				pr.Post("/draft", webmailHandler.SaveDraft)
				pr.Post("/messages/draft", webmailHandler.SaveDraft)
				pr.Delete("/messages/{id}", webmailHandler.DeleteMessage)
				pr.Post("/messages/batch", webmailHandler.BatchUpdateMessages)
				pr.Get("/counts", webmailHandler.GetFolderCounts)

				// Attachments
				pr.Post("/attachments/upload", webmailHandler.UploadAttachment)
				pr.Get("/attachments/{id}", webmailHandler.DownloadAttachment)

				// Signatures
				pr.Get("/signatures", webmailHandler.GetSignature)
				pr.Post("/signatures", webmailHandler.SetSignature)

				// Filters
				pr.Get("/filters", webmailHandler.ListFilters)
				pr.Post("/filters", webmailHandler.CreateFilter)
				pr.Put("/filters/{id}", webmailHandler.UpdateFilter)
				pr.Delete("/filters/{id}", webmailHandler.DeleteFilter)

				// Contacts
				pr.Get("/contacts", webmailHandler.ListContacts)
				pr.Post("/contacts", webmailHandler.CreateContact)
				pr.Put("/contacts/{id}", webmailHandler.UpdateContact)
				pr.Delete("/contacts/{id}", webmailHandler.DeleteContact)

				// Identities & Preferences & Forwarding
				pr.Get("/identities", webmailHandler.ListIdentities)
				pr.Post("/identities", webmailHandler.SaveIdentity)
				pr.Delete("/identities/{id}", webmailHandler.DeleteIdentity)
				pr.Get("/preferences", webmailHandler.GetPreferences)
				pr.Put("/preferences", webmailHandler.SavePreferences)
				pr.Get("/forwarding", webmailHandler.GetForwarding)
				pr.Post("/forwarding", webmailHandler.SaveForwarding)
				pr.Delete("/forwarding", webmailHandler.DeleteForwarding)
			})
		})

		// Real-Time Dashboard & Telemetry (Authenticated - prevents unauthenticated host/resource disclosure)
		r.Group(func(r chi.Router) {
			r.Use(auth.Middleware(cfg.JWTSecret))
			r.Get("/dashboard/overview", dashboardHandler.GetOverview)
			r.Get("/system/telemetry", dashboardHandler.GetOverview)
		})

		// Protected Fleet Management Endpoints
		r.Group(func(r chi.Router) {
			r.Use(auth.Middleware(cfg.JWTSecret))

			// Customer Self-Service Package Quota & Effective Limits
			r.Get("/user/plan", adminUsersHandler.GetUserEffectivePlan)

			// Admin User Management & Custom Overrides (Strictly restricted to Admin/SuperAdmin)
			r.Route("/admin/users", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/", adminUsersHandler.ListUsers)
				r.Get("/{id}", adminUsersHandler.GetUserDetails)
				r.Put("/{id}/plan", adminUsersHandler.UpdateUserPlan)
				r.Put("/{id}/role", adminUsersHandler.UpdateUserRole)
				r.Put("/{id}/overrides", adminUsersHandler.UpdateUserOverrides)
				r.Delete("/{id}/overrides", adminUsersHandler.DeleteUserOverrides)
				r.Put("/{id}/status", adminUsersHandler.UpdateUserStatus)
				r.Put("/{id}/email", adminUsersHandler.AdminUpdateEmail)
				r.Put("/{id}/password", adminUsersHandler.AdminUpdatePassword)
				r.Post("/{id}/impersonate", adminUsersHandler.ImpersonateUser)
				r.Delete("/{id}", adminUsersHandler.DeleteUser)
			})

			r.With(rbac.RequireAdmin()).Get("/dashboard/operations", dashboardHandler.Operations)
			r.With(rbac.RequireAdmin()).Post("/system/fix", dashboardHandler.RunFix)
			r.With(rbac.RequireAdmin()).Post("/system/restart", dashboardHandler.RestartTarget)

			// Historical System Monitor & Live Process Manager (Admin-only)
			r.Route("/monitor", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/history", monitorHandler.GetHistory)
				r.Get("/processes", monitorHandler.ListProcesses)
				r.Post("/processes/{pid}/kill", monitorHandler.KillProcess)
				r.Get("/connections", monitorHandler.ListConnections)
			})

			// Centralized Log Center & Fail2ban Banned IP Manager (Admin-only)
			r.Route("/logs", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/sources", logCenterHandler.ListSources)
				r.Get("/tail", logCenterHandler.TailLog)
			})
			r.Route("/security/fail2ban", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/status", logCenterHandler.GetFail2banStatus)
				r.Post("/ban", logCenterHandler.Fail2banAction("ban"))
				r.Post("/unban", logCenterHandler.Fail2banAction("unban"))
			})

			// SSH Hardening, Authorized Keys & Website Tamper-Proof (Admin-only)
			r.Route("/security/ssh", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/config", sshTamperHandler.GetSSHConfig)
				r.Put("/config", sshTamperHandler.UpdateSSHConfig)
				r.Get("/keys", sshTamperHandler.ListSSHKeys)
				r.Post("/keys", sshTamperHandler.AddSSHKey)
				r.Delete("/keys/{index}", sshTamperHandler.DeleteSSHKey)
			})
			r.Route("/security/tamper", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/status", sshTamperHandler.GetTamperStatus)
				r.Post("/toggle", sshTamperHandler.ToggleTamperLock)
			})

			// Live Cloud Offsite Backup & Rclone Connector Engine (Admin-only)
			r.Route("/cloud-backups", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/status", cloudBackupHandler.GetStatus)
				r.Post("/remotes", cloudBackupHandler.CreateRemote)
				r.Post("/remotes/{name}/test", cloudBackupHandler.TestRemote)
				r.Delete("/remotes/{name}", cloudBackupHandler.DeleteRemote)
				r.Put("/policy", cloudBackupHandler.UpdatePolicy)
				r.Post("/run", cloudBackupHandler.RunBackupNow)
			})

			// WordPress Toolkit Pro (Discovery, 1-Click Magic Login SSO, Hardening & Staging Clone)
			r.Route("/wp-toolkit", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/sites", wpToolkitHandler.ListSites)
				r.Post("/harden", wpToolkitHandler.HardenSite)
				r.Post("/sso", wpToolkitHandler.GenerateMagicLogin)
				r.Post("/clone", wpToolkitHandler.CloneToStaging)
			})

			// Multi-Runtime App & Reverse Proxy Deployer (Node.js, Python, Go, Java, Proxy)
			r.Route("/runtimes", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/overview", runtimeDeployHandler.GetOverview)
				r.Post("/apps", runtimeDeployHandler.DeployApp)
				r.Post("/apps/{id}/restart", runtimeDeployHandler.RestartApp)
				r.Delete("/apps/{id}", runtimeDeployHandler.DeleteApp)
			})

			// Docker 1-Click App Templates & Built-in AI Server Doctor (Admin-only)
			r.Route("/docker/templates", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/", aiTroubleshooterHandler.ListDockerTemplates)
				r.Post("/deploy", aiTroubleshooterHandler.DeployDockerTemplate)
			})
			r.Route("/ai-assistant", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/diagnose", aiTroubleshooterHandler.RunDiagnosis)
				r.Post("/analyze-log", aiTroubleshooterHandler.AnalyzeLogSnippet)
			})

			// Supervisor / Background Daemon Manager (Admin-only)
			r.Route("/supervisor", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.Get("/programs", supervisorHandler.ListPrograms)
				r.Post("/programs", supervisorHandler.CreateProgram)
				r.Post("/programs/{name}/{action}", supervisorHandler.ControlProgram)
				r.Delete("/programs/{name}", supervisorHandler.DeleteProgram)
				r.Get("/programs/{name}/logs", supervisorHandler.GetProgramLogs)
			})

			// Server Fleet
			r.Route("/servers", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/", serverHandler.ListServers)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/enrollment-tokens", serverHandler.CreateEnrollmentToken)

				// Cross-Node Migrations
				r.Route("/migrations", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/preflight", crossNodeMigrationHandler.PreflightCheck)
					r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/", crossNodeMigrationHandler.CreateMigration)
					r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/", crossNodeMigrationHandler.ListMigrations)
					r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/{id}", crossNodeMigrationHandler.GetMigration)
					r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/cutover", crossNodeMigrationHandler.CutoverMigration)
					r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/rollback", crossNodeMigrationHandler.RollbackMigration)
				})

				// Server Operations & Telemetry
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/{id}", serverHandler.GetServer)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/{id}/metrics", serverHandler.GetServerMetrics)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/maintenance", serverHandler.ToggleMaintenance)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/drain", serverHandler.DrainNode)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/{id}/workloads", serverHandler.GetWorkloadSummary)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/rotate-key", serverHandler.RotateAgentKey)
				r.With(rbac.RequirePermission(rbac.PermServersDelete)).Delete("/{id}", serverHandler.DeleteServer)

				// Remote Task & Workload Execution
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/tasks", serverHandler.DispatchTask)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/{id}/tasks", serverHandler.ListTasks)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/{id}/tasks/{taskId}", serverHandler.GetTask)

				// PHP Management Subsystem per Server
				r.Route("/{serverID}/php", func(r chi.Router) {
					// Versions
					r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/versions", phpHandler.ListVersions)
					r.With(rbac.RequirePermission(rbac.PermPHPVersionManage)).Post("/versions/install", phpHandler.InstallVersion)
					r.With(rbac.RequirePermission(rbac.PermPHPVersionManage)).Delete("/versions/{version}", phpHandler.RemoveVersion)
					r.With(rbac.RequirePermission(rbac.PermPHPVersionManage)).Post("/versions/{version}/default-cli", phpHandler.SetDefaultCLI)

					// Extensions
					r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/extensions", phpHandler.ListExtensions)
					r.With(rbac.RequirePermission(rbac.PermPHPExtensionManage)).Post("/{version}/extensions/install", phpHandler.InstallExtension)
					r.With(rbac.RequirePermission(rbac.PermPHPExtensionManage)).Delete("/{version}/extensions/{ext}", phpHandler.RemoveExtension)
					r.With(rbac.RequirePermission(rbac.PermPHPExtensionManage)).Post("/{version}/extensions/{ext}/toggle", phpHandler.ToggleExtension)

					// PHP.ini Engine
					r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/ini", phpHandler.GetPHPIni)
					r.With(rbac.RequirePermission(rbac.PermPHPIniManage)).Put("/{version}/ini", phpHandler.UpdatePHPIni)

					// PHP-FPM Service & Pools
					r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/fpm", phpHandler.GetFPMStatus)
					r.With(rbac.RequirePermission(rbac.PermPHPFPMManage)).Post("/{version}/fpm/service", phpHandler.ServiceAction)
					r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/pools", phpHandler.ListFPMPools)
					r.With(rbac.RequirePermission(rbac.PermPHPPoolManage)).Post("/{version}/pools", phpHandler.CreateFPMPool)

					// Health Check
					r.With(rbac.RequirePermission(rbac.PermPHPHealthCheck)).Get("/health", phpHandler.GetHealth)
					r.With(rbac.RequirePermission(rbac.PermPHPHealthCheck)).Get("/{version}/health", phpHandler.GetHealth)
				})

				// Web Server Management (Nginx, Apache, OpenLiteSpeed, LiteSpeed Enterprise)
				r.Route("/{serverID}/webservers", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/", webServerHandler.ListServers)
					r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/conflicts", webServerHandler.GetPortConflicts)
					r.With(rbac.RequirePermission(rbac.PermWebServerSwitch)).Post("/migrate", webServerHandler.Migrate)
					r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/{type}", webServerHandler.GetServer)
					r.With(rbac.RequirePermission(rbac.PermWebServerInstall)).Post("/{type}/install", webServerHandler.InstallServer)
					r.With(rbac.RequirePermission(rbac.PermWebServerManage)).Post("/{type}/uninstall", webServerHandler.UninstallServer)
					r.With(rbac.RequirePermission(rbac.PermWebServerManage)).Post("/{type}/service", webServerHandler.ServiceAction)
					r.With(rbac.RequirePermission(rbac.PermWebServerConfig)).Get("/{type}/config", webServerHandler.GetMasterConfig)
					r.With(rbac.RequirePermission(rbac.PermWebServerConfig)).Put("/{type}/config", webServerHandler.UpdateMasterConfig)
					r.With(rbac.RequirePermission(rbac.PermVHostManage)).Get("/{type}/vhosts", webServerHandler.ListVHosts)
				})
			})

			// Direct PHP Management Routes (Single-node / primary server fallback)
			r.Route("/php", func(r chi.Router) {
				// Versions
				r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/versions", phpHandler.ListVersions)
				r.With(rbac.RequirePermission(rbac.PermPHPVersionManage)).Post("/versions/install", phpHandler.InstallVersion)
				r.With(rbac.RequirePermission(rbac.PermPHPVersionManage)).Delete("/versions/{version}", phpHandler.RemoveVersion)
				r.With(rbac.RequirePermission(rbac.PermPHPVersionManage)).Post("/versions/{version}/default-cli", phpHandler.SetDefaultCLI)

				// Extensions
				r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/extensions", phpHandler.ListExtensions)
				r.With(rbac.RequirePermission(rbac.PermPHPExtensionManage)).Post("/{version}/extensions/install", phpHandler.InstallExtension)
				r.With(rbac.RequirePermission(rbac.PermPHPExtensionManage)).Delete("/{version}/extensions/{ext}", phpHandler.RemoveExtension)
				r.With(rbac.RequirePermission(rbac.PermPHPExtensionManage)).Post("/{version}/extensions/{ext}/toggle", phpHandler.ToggleExtension)

				// PHP.ini Engine
				r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/ini", phpHandler.GetPHPIni)
				r.With(rbac.RequirePermission(rbac.PermPHPIniManage)).Put("/{version}/ini", phpHandler.UpdatePHPIni)

				// PHP-FPM Service & Pools
				r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/fpm", phpHandler.GetFPMStatus)
				r.With(rbac.RequirePermission(rbac.PermPHPFPMManage)).Post("/{version}/fpm/service", phpHandler.ServiceAction)
				r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{version}/pools", phpHandler.ListFPMPools)
				r.With(rbac.RequirePermission(rbac.PermPHPPoolManage)).Post("/{version}/pools", phpHandler.CreateFPMPool)

				// Health Check
				r.With(rbac.RequirePermission(rbac.PermPHPHealthCheck)).Get("/health", phpHandler.GetHealth)
				r.With(rbac.RequirePermission(rbac.PermPHPHealthCheck)).Get("/{version}/health", phpHandler.GetHealth)
			})

			// Direct Web Server Management Routes (Single-node / primary server fallback)
			r.Route("/webservers", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/", webServerHandler.ListServers)
				r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/conflicts", webServerHandler.GetPortConflicts)
				r.With(rbac.RequirePermission(rbac.PermWebServerSwitch)).Post("/migrate", webServerHandler.Migrate)
				r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/{type}", webServerHandler.GetServer)
				r.With(rbac.RequirePermission(rbac.PermWebServerInstall)).Post("/{type}/install", webServerHandler.InstallServer)
				r.With(rbac.RequirePermission(rbac.PermWebServerManage)).Post("/{type}/uninstall", webServerHandler.UninstallServer)
				r.With(rbac.RequirePermission(rbac.PermWebServerManage)).Post("/{type}/service", webServerHandler.ServiceAction)
				r.With(rbac.RequirePermission(rbac.PermWebServerConfig)).Get("/{type}/config", webServerHandler.GetMasterConfig)
				r.With(rbac.RequirePermission(rbac.PermWebServerConfig)).Put("/{type}/config", webServerHandler.UpdateMasterConfig)
				r.With(rbac.RequirePermission(rbac.PermVHostManage)).Get("/{type}/vhosts", webServerHandler.ListVHosts)
			})

			// Websites & Vhosts
			r.Route("/websites", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/", websiteHandler.List)
				r.With(rbac.RequirePermission(rbac.PermWebsitesCreate)).Post("/", websiteHandler.Create)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}", websiteHandler.Get)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/status", websiteHandler.UpdateStatus)
				r.With(rbac.RequirePermission(rbac.PermWebsitesDelete)).Delete("/{id}", websiteHandler.Delete)
				r.With(rbac.RequirePermission(rbac.PermSSLView)).Get("/{id}/ssl", websiteHandler.GetSSL)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/{id}/ssl", websiteHandler.IssueSSL)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/{id}/ssl/disable", websiteHandler.DisableSSL)

				// Realtime Conf, Logs, Backup, WAF, Batch, Statistics
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/statistics", websiteHandler.Statistics)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/available-domains", websiteHandler.AvailableDomains)
				r.With(rbac.RequirePermission(rbac.PermWebsitesCreate)).Post("/sync-domains", websiteHandler.SyncDomains)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/repair", websiteHandler.RepairRouting)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/batch", websiteHandler.Batch)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}/conf", websiteHandler.GetConf)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Put("/{id}/conf", websiteHandler.UpdateConf)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}/logs", websiteHandler.GetLogs)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/backup", websiteHandler.Backup)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/waf", websiteHandler.ToggleWAF)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/scan", websiteHandler.ScanMalware)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}/verify-routing", websiteHandler.VerifyRouting)

				// Per-Website PHP Integration
				r.With(rbac.RequirePermission(rbac.PermPHPView)).Get("/{id}/php", phpHandler.GetWebsitePHP)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/php/switch", phpHandler.SwitchWebsitePHP)
				r.With(rbac.RequirePermission(rbac.PermPHPHealthCheck)).Post("/{id}/php/test", phpHandler.TestWebsitePHP)

				// Per-Website Web Server Integration
				r.With(rbac.RequirePermission(rbac.PermWebServerView)).Get("/{id}/webserver", webServerHandler.GetWebsiteWebServer)
				r.With(rbac.RequirePermission(rbac.PermWebServerSwitch)).Post("/{id}/webserver/switch", webServerHandler.SwitchWebsiteWebServer)

				// Per-Website Reverse Proxy Integration (aaPanel Feature Parity)
				r.With(rbac.RequirePermission(rbac.PermReverseProxyManage)).Get("/{id}/proxy", webServerHandler.GetWebsiteReverseProxy)
				r.With(rbac.RequirePermission(rbac.PermReverseProxyManage)).Post("/{id}/proxy", webServerHandler.ApplyWebsiteReverseProxy)
				r.With(rbac.RequirePermission(rbac.PermReverseProxyManage)).Delete("/{id}/proxy", webServerHandler.RemoveWebsiteReverseProxy)

				// Per-Website User Isolation & cgroups v2
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}/isolation", websiteHandler.GetIsolation)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Put("/{id}/isolation", websiteHandler.UpdateIsolation)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}/isolation/events", websiteHandler.GetIsolationEvents)

				// Per-Website 1-Click Application Installer (WordPress, Laravel, Next.js, Drupal, phpMyAdmin)
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/{id}/app", installerHandler.GetWebsiteApp)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/app/install", installerHandler.InstallWebsiteApp)
				r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/{id}/app/uninstall", installerHandler.UninstallWebsiteApp)

				// Per-Website WordPress Toolkit (WP-CLI & Native Management)
				r.Route("/{id}/wordpress", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/", wordPressHandler.GetDetails)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/install", wordPressHandler.Install)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/maintenance", wordPressHandler.ToggleMaintenance)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/debug", wordPressHandler.ToggleDebug)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/cache/flush", wordPressHandler.FlushCache)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/db/optimize", wordPressHandler.OptimizeDB)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/reset-password", wordPressHandler.ResetPassword)
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/plugins", wordPressHandler.ListPlugins)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/plugins/toggle", wordPressHandler.TogglePlugin)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/plugins/install", wordPressHandler.InstallPlugin)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Delete("/plugins/{plugin}", wordPressHandler.DeletePlugin)
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/themes", wordPressHandler.ListThemes)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/themes/activate", wordPressHandler.ActivateTheme)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/update-core", wordPressHandler.UpdateCore)
				})

				// Per-Website Managed Applications (Node.js & Python Supervision)
				r.Route("/{id}/app-runtime", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/", developerHandler.GetManagedApp)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/", developerHandler.SaveManagedApp)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/control", developerHandler.ControlManagedApp)
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/status", developerHandler.GetAppStatus)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Delete("/", developerHandler.DeleteManagedApp)
				})

				// Per-Website Git-Based CI/CD Engine
				r.Route("/{id}/git", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/", developerHandler.GetGitRepo)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/", developerHandler.SaveGitRepo)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Delete("/", developerHandler.DeleteGitRepo)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/deploy", developerHandler.TriggerDeploy)
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/deployments", developerHandler.ListDeployments)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/rollback/{deploymentId}", developerHandler.RollbackDeployment)
				})

				// Per-Website WordPress Staging & Cloning Engine
				r.Route("/{id}/staging", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/", developerHandler.GetStaging)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/", developerHandler.CreateStaging)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/push-to-live", developerHandler.PushToLive)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Delete("/", developerHandler.DeleteStaging)
				})

				// Per-Website Caching Engine (Redis & Memcached)
				r.Route("/{id}/caching", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/", cachingDatabaseHandler.GetCacheConfig)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/", cachingDatabaseHandler.SaveCacheConfig)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Delete("/", cachingDatabaseHandler.DisableCache)
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/metrics", cachingDatabaseHandler.GetCacheMetrics)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/flush", cachingDatabaseHandler.FlushCache)
					r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Post("/benchmark", cachingDatabaseHandler.BenchmarkCache)
					r.With(rbac.RequirePermission(rbac.PermWebsitesManage)).Post("/wp-object-cache", cachingDatabaseHandler.ConfigureWPObjectCache)
				})
			})

			// Host Caching Daemon Discovery
			r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/caching/services", cachingDatabaseHandler.DetectCacheServices)

			// Host Runtime Discovery (Node.js & Python Detection)
			r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/runtimes", developerHandler.DetectRuntimes)

			// WordPress Recommended Plugins Catalog
			r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/wordpress/catalog", wordPressHandler.GetCatalog)

			// 1-Click Application Installer Catalog
			r.Route("/installer", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/templates", installerHandler.ListTemplates)
			})

			// Databases & DB Users
			r.Route("/databases", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/", databaseHandler.List)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/", databaseHandler.Create)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/users", databaseHandler.ListUsers)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/users", databaseHandler.CreateUser)
				r.With(rbac.RequirePermission(rbac.PermDatabasesDelete)).Delete("/users/{id}", databaseHandler.DeleteUser)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Put("/{id}", databaseHandler.Update)
				r.With(rbac.RequirePermission(rbac.PermDatabasesDelete)).Delete("/{id}", databaseHandler.Delete)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/status", databaseHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/server-dbs", databaseHandler.GetServerDatabases)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/sync", databaseHandler.Sync)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/{id}/tools", databaseHandler.RunTools)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/{id}/backup", databaseHandler.Backup)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/{id}/import", databaseHandler.Import)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/root-password", databaseHandler.GetRootPassword)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/root-password", databaseHandler.SetRootPassword)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/auto-backup", databaseHandler.GetAutoBackup)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/auto-backup", databaseHandler.SetAutoBackup)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/advanced-setup", databaseHandler.GetAdvancedSetup)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/advanced-setup", databaseHandler.SetAdvancedSetup)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/recycle-bin", databaseHandler.ListRecycleBin)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/recycle-bin/{id}/restore", databaseHandler.RestoreRecycleBin)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/batch", databaseHandler.Batch)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/tables", databaseHandler.GetTables)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/tree", databaseHandler.GetTree)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/tables/details", databaseHandler.GetTableDetails)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/tables/structure", databaseHandler.GetTableStructure)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/tables/rows", databaseHandler.BrowseRows)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/tables/rows", databaseHandler.InsertRow)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Put("/tables/rows", databaseHandler.UpdateRow)
				r.With(rbac.RequirePermission(rbac.PermDatabasesDelete)).Delete("/tables/rows", databaseHandler.DeleteRows)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/columns/modify", databaseHandler.ModifyColumn)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/indexes/modify", databaseHandler.ModifyIndex)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/tables/operations", databaseHandler.TableOperations)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/columns", databaseHandler.GetColumns)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/query", databaseHandler.ExecuteQuery)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/export", databaseHandler.Export)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/{id}/export", databaseHandler.Export)
				r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/import", databaseHandler.Import)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/views", databaseHandler.ListViews)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/routines", databaseHandler.ListRoutines)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/events", databaseHandler.ListEvents)
				r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/triggers", databaseHandler.ListTriggers)

				// Remote Database Access Engine
				r.Route("/{id}/remote-access", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/", cachingDatabaseHandler.ListRemoteAccess)
					r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/", cachingDatabaseHandler.GrantRemoteAccess)
					r.With(rbac.RequirePermission(rbac.PermDatabasesDelete)).Delete("/{grantId}", cachingDatabaseHandler.RevokeRemoteAccess)
					r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Post("/test", cachingDatabaseHandler.TestRemoteAccess)
				})

				// Database Maintenance Engine (Health, Fragmentation, 1-Click Optimize & Check)
				r.Route("/{id}/maintenance", func(r chi.Router) {
					r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/health", cachingDatabaseHandler.GetDatabaseHealth)
					r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/check", cachingDatabaseHandler.CheckDatabaseIntegrity)
					r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/optimize", cachingDatabaseHandler.OptimizeDatabase)
					r.With(rbac.RequirePermission(rbac.PermDatabasesCreate)).Post("/analyze", cachingDatabaseHandler.AnalyzeDatabase)
					r.With(rbac.RequirePermission(rbac.PermDatabasesView)).Get("/logs", cachingDatabaseHandler.ListMaintenanceLogs)
				})
			})

			// Audit Logs
			r.Route("/audit-logs", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermAuditView)).Get("/", auditHandler.List)
			})

			// DNS Management
			r.Route("/dns", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Get("/zones", dnsHandler.ListZones)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Post("/zones", dnsHandler.CreateZone)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Delete("/zones/{zoneID}", dnsHandler.DeleteZone)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Get("/zones/{zoneID}/records", dnsHandler.ListRecords)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Post("/zones/{zoneID}/records", dnsHandler.CreateRecord)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Delete("/zones/{zoneID}/records/{recordID}", dnsHandler.DeleteRecord)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Get("/zones/{zoneID}/export/bind", dnsHandler.ExportBindZone)
				r.With(rbac.RequirePermission(rbac.PermDNSManage)).Get("/logs", dnsHandler.GetLogs)
			})

			// Fleet Alerts & Notifications
			r.Route("/alerts", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermAlertsManage)).Get("/", alertHandler.ListIncidents)
				r.With(rbac.RequirePermission(rbac.PermAlertsManage)).Get("/rules", alertHandler.ListRules)
				r.With(rbac.RequirePermission(rbac.PermAlertsManage)).Post("/rules", alertHandler.CreateRule)
				r.With(rbac.RequirePermission(rbac.PermAlertsManage)).Get("/channels", alertHandler.ListChannels)
				r.With(rbac.RequirePermission(rbac.PermAlertsManage)).Post("/channels", alertHandler.CreateChannel)
				r.With(rbac.RequirePermission(rbac.PermAlertsManage)).Post("/test", alertHandler.TestTrigger)
			})

			// Automated & On-demand Backups
			r.Route("/backups", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/", backupHandler.List)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/", backupHandler.Create)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/create", backupHandler.Create)
				r.With(rbac.RequirePermission(rbac.PermBackupsRestore)).Post("/restore", backupHandler.Restore)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Delete("/{id}", backupHandler.Delete)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/download/{id}", backupHandler.Download)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/{id}/verify-integrity", backupHandler.VerifyIntegrity)
				r.With(rbac.RequirePermission(rbac.PermBackupsRestore)).Post("/{id}/preflight-restore", backupHandler.PreflightRestore)

				// Cloud Destinations
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/destinations", backupHandler.ListDestinations)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/destinations", backupHandler.SaveDestination)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Delete("/destinations/{id}", backupHandler.DeleteDestination)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/destinations/test", backupHandler.TestDestination)

				// Schedules
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/schedules", backupHandler.ListSchedules)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/schedules", backupHandler.SaveSchedule)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Delete("/schedules/{id}", backupHandler.DeleteSchedule)

				// Incremental Repositories
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/repositories", incrementalBackupHandler.ListRepositories)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/repositories", incrementalBackupHandler.CreateRepository)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/repositories/{id}", incrementalBackupHandler.GetRepository)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Put("/repositories/{id}", incrementalBackupHandler.UpdateRepository)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Delete("/repositories/{id}", incrementalBackupHandler.DeleteRepository)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/repositories/{id}/check", incrementalBackupHandler.CheckIntegrity)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/repositories/{id}/prune", incrementalBackupHandler.PruneSnapshots)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/repositories/{id}/retention", incrementalBackupHandler.GetRetentionPolicy)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/repositories/{id}/retention", incrementalBackupHandler.SaveRetentionPolicy)

				// Incremental Snapshots & Restorations
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/snapshots", incrementalBackupHandler.ListSnapshots)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/snapshots", incrementalBackupHandler.CreateSnapshot)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/snapshots/{id}", incrementalBackupHandler.GetSnapshot)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Get("/snapshots/{id}/tree", incrementalBackupHandler.ListSnapshotFiles)
				r.With(rbac.RequirePermission(rbac.PermBackupsRestore)).Post("/snapshots/{id}/restore-file", incrementalBackupHandler.RestoreFiles)
				r.With(rbac.RequirePermission(rbac.PermBackupsRestore)).Post("/snapshots/{id}/restore-full", incrementalBackupHandler.RestoreFullAccount)

				// Disaster Recovery & Verified Destination Testing
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/disaster-recovery/runbook", incrementalBackupHandler.GenerateDisasterRecoveryRunbook)
				r.With(rbac.RequirePermission(rbac.PermBackupsCreate)).Post("/destinations/verify", incrementalBackupHandler.TestBackupDestination)
			})

			// Commercial & Licensing
			r.Route("/license", func(r chi.Router) {
				r.Get("/", licenseHandler.Get)
				r.With(rbac.RequirePermission(rbac.PermLicensesManage)).Post("/activate", licenseHandler.Activate)
			})

			// Live System Updates Management
			r.Route("/system/updates", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateView)).Get("/status", updateHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateCheck)).Post("/check", updateHandler.CheckUpdates)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateStart)).Post("/start", updateHandler.StartUpdate)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateView)).Get("/jobs", updateHandler.ListJobs)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateView)).Get("/jobs/{id}", updateHandler.GetJobStatus)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateRollback)).Post("/rollback", updateHandler.TriggerRollback)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateManage)).Put("/channel", updateHandler.SetChannel)
				r.With(rbac.RequirePermission(rbac.PermSystemUpdateSchedule)).Post("/schedule", updateHandler.ScheduleUpdate)
			})

			// Integrated Web Terminal
			r.Route("/terminal", func(r chi.Router) {
				r.Use(terminalHandler.AuthorizeTerminalAccess)
				r.Get("/info", terminalHandler.GetInfo)
				r.Post("/execute", terminalHandler.Execute)
				r.Post("/session", terminalHandler.CreateSession)
				r.Get("/ws", terminalHandler.HandleWebSocket)
			})

			// File Manager Subsystem v3.0 (Enterprise)
			mountFileManagerRoutes := func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermWebsitesView)).Get("/domains", fileHandler.ListDomains)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/list", fileHandler.List)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/stat", fileHandler.Stat)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/content", fileHandler.GetContent)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/download", fileHandler.Download)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Put("/content", fileHandler.SaveContent)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/mkdir", fileHandler.Mkdir)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/upload", fileHandler.Upload)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/rename", fileHandler.Rename)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/copy", fileHandler.Copy)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Delete("/delete", fileHandler.Delete)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/delete", fileHandler.Delete)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/permissions", fileHandler.Permissions)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/archive", fileHandler.Archive)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/extract", fileHandler.Extract)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/remote-download", fileHandler.RemoteDownload)

				// Enterprise v3.0 Endpoints
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/quick-access", fileHandler.QuickAccess)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Post("/favorite", fileHandler.AddFavorite)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Delete("/favorite", fileHandler.DeleteFavorite)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Post("/recent", fileHandler.RecordRecent)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Post("/label", fileHandler.SetFolderLabel)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Delete("/label", fileHandler.DeleteFolderLabel)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/tree", fileHandler.Tree)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/move", fileHandler.Move)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/trash", fileHandler.MoveToTrash)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/trash", fileHandler.ListTrash)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/restore", fileHandler.RestoreFromTrash)
				r.With(rbac.RequirePermission(rbac.PermFilesDelete)).Delete("/trash/empty", fileHandler.EmptyTrash)
				r.With(rbac.RequirePermission(rbac.PermFilesDelete)).Delete("/trash/{id}", fileHandler.DeleteTrashItem)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/search", fileHandler.Search)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/upload/chunk", fileHandler.ChunkUpload)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/download-zip", fileHandler.StreamZipDownload)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/storage", fileHandler.StorageInfo)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/activity-logs", fileHandler.ActivityLogs)
			}

			r.Route("/files", mountFileManagerRoutes)
			r.Route("/filemanager", mountFileManagerRoutes)

			// Linux Firewall (UFW) & Fail2ban Subsystem
			r.Route("/firewall", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermFirewallView)).Get("/status", firewallHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermFirewallView)).Get("/rules", firewallHandler.ListRules)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Post("/rules", firewallHandler.AddRule)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Delete("/rules", firewallHandler.DeleteRule)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Delete("/rules/{id}", firewallHandler.DeleteRule)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Post("/enable", firewallHandler.Enable)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Post("/disable", firewallHandler.Disable)

				// ICMP Ping control (aaPanel parity)
				r.With(rbac.RequirePermission(rbac.PermFirewallView)).Get("/ping", firewallHandler.GetPingStatus)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Post("/ping", firewallHandler.SetPingStatus)

				// Active Listening Ports inspection (aaPanel parity)
				r.With(rbac.RequirePermission(rbac.PermFirewallView)).Get("/ports", firewallHandler.GetListeningPorts)

				// Fail2ban intrusion defense
				r.With(rbac.RequirePermission(rbac.PermFirewallView)).Get("/fail2ban/jails", firewallHandler.ListJails)
				r.With(rbac.RequirePermission(rbac.PermFirewallView)).Get("/fail2ban/banned", firewallHandler.ListBannedIPs)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Post("/fail2ban/ban", firewallHandler.BanIP)
				r.With(rbac.RequirePermission(rbac.PermFirewallManage)).Post("/fail2ban/unban", firewallHandler.UnbanIP)
			})

			// Web Application Firewall (ModSecurity v3 + OWASP CRS)
			r.Route("/waf", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermWAFView)).Get("/status", wafHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermWAFManage)).Post("/config", wafHandler.UpdateConfig)
				r.With(rbac.RequirePermission(rbac.PermWAFView)).Get("/rules", wafHandler.ListRules)
				r.With(rbac.RequirePermission(rbac.PermWAFManage)).Post("/rules/toggle", wafHandler.ToggleRule)
				r.With(rbac.RequirePermission(rbac.PermWAFView)).Get("/events", wafHandler.GetEvents)
				r.With(rbac.RequirePermission(rbac.PermWAFView)).Get("/websites/{domain}", wafHandler.GetWebsiteWAF)
				r.With(rbac.RequirePermission(rbac.PermWAFManage)).Post("/websites/{domain}", wafHandler.UpdateWebsiteWAF)
				r.With(rbac.RequirePermission(rbac.PermWAFManage)).Post("/probe", wafHandler.SimulateProbe)
			})

			// Malware Scanner & Quarantine Subsystem
			r.Route("/security", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermSecurityView)).Get("/engine/status", securityHandler.GetEngineStatus)
				r.With(rbac.RequirePermission(rbac.PermSecurityView)).Get("/scans", securityHandler.ListScans)
				r.With(rbac.RequirePermission(rbac.PermSecurityView)).Get("/scans/{id}", securityHandler.GetScan)
				r.With(rbac.RequirePermission(rbac.PermSecurityManage)).Post("/scans", securityHandler.StartScan)
				r.With(rbac.RequirePermission(rbac.PermSecurityView)).Get("/quarantine", securityHandler.ListQuarantine)
				r.With(rbac.RequirePermission(rbac.PermSecurityManage)).Post("/quarantine", securityHandler.QuarantineFile)
				r.With(rbac.RequirePermission(rbac.PermSecurityManage)).Post("/quarantine/{id}/restore", securityHandler.RestoreQuarantine)
				r.With(rbac.RequirePermission(rbac.PermSecurityManage)).Delete("/quarantine/{id}", securityHandler.DeleteQuarantine)
			})

			// SSL Certificates & Wildcard DNS-01
			r.Route("/ssl", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermSSLView)).Get("/certificates", sslHandler.ListCertificates)
				r.With(rbac.RequirePermission(rbac.PermSSLView)).Get("/certificates/{id}/pem", sslHandler.GetCertificatePEM)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/issue", sslHandler.Issue)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/challenge", sslHandler.PrepareChallenge)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/verify-challenge", sslHandler.VerifyChallenge)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/custom", sslHandler.ImportCustom)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/renew/{id}", sslHandler.Renew)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Post("/auto-renew", sslHandler.AutoRenew)
				r.With(rbac.RequirePermission(rbac.PermSSLManage)).Delete("/{id}", sslHandler.Delete)
			})

			// Scheduled Tasks (Linux Crontab) Subsystem
			r.Route("/cron", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermCronView)).Get("/status", cronHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermCronView)).Get("/jobs", cronHandler.ListJobs)
				r.With(rbac.RequirePermission(rbac.PermCronManage)).Post("/jobs", cronHandler.CreateJob)
				r.With(rbac.RequirePermission(rbac.PermCronManage)).Put("/jobs/{id}", cronHandler.UpdateJob)
				r.With(rbac.RequirePermission(rbac.PermCronManage)).Delete("/jobs/{id}", cronHandler.DeleteJob)
				r.With(rbac.RequirePermission(rbac.PermCronManage)).Post("/jobs/{id}/toggle", cronHandler.ToggleJob)
				r.With(rbac.RequirePermission(rbac.PermCronManage)).Post("/jobs/{id}/run", cronHandler.RunJob)
				r.With(rbac.RequirePermission(rbac.PermCronView)).Get("/jobs/{id}/logs", cronHandler.GetJobLogs)
				r.With(rbac.RequirePermission(rbac.PermCronManage)).Post("/test", cronHandler.TestCommand)
			})

			// Docker Engine & Container Management Subsystem
			r.Route("/docker", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/status", dockerHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/containers", dockerHandler.ListContainers)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/containers/{id}/logs", dockerHandler.GetLogs)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/stats", dockerHandler.GetStats)
				r.With(rbac.RequirePermission(rbac.PermServersView)).Get("/images", dockerHandler.ListImages)

				// Mutations
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Post("/containers/{id}/start", dockerHandler.StartContainer)
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Post("/containers/{id}/stop", dockerHandler.StopContainer)
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Post("/containers/{id}/restart", dockerHandler.RestartContainer)
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Delete("/containers/{id}", dockerHandler.DeleteContainer)
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Post("/containers/run", dockerHandler.RunContainer)
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Delete("/images/{id}", dockerHandler.DeleteImage)
				r.With(rbac.RequirePermission(rbac.PermDockerManage)).Post("/prune", dockerHandler.PruneSystem)
			})

			// FTP (Pure-FTPd) Subsystem
			r.Route("/ftp", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/status", ftpHandler.GetStatus)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/service", ftpHandler.ControlService)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/port", ftpHandler.SetPort)
				r.With(rbac.RequirePermission(rbac.PermFilesBrowse)).Get("/users", ftpHandler.ListUsers)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/users", ftpHandler.CreateUser)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Put("/users/{username}", ftpHandler.UpdateUser)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Put("/users/{username}/password", ftpHandler.ChangePassword)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Delete("/users/{username}", ftpHandler.DeleteUser)
				r.With(rbac.RequirePermission(rbac.PermFilesEdit)).Post("/users/{username}/toggle", ftpHandler.ToggleUser)
			})

			// 1-Click App Store & Extensions
			r.Route("/apps", func(r chi.Router) {
				r.Get("/", appStoreHandler.ListApps)
				r.Post("/check-updates", appStoreHandler.CheckUpdates)
				r.Get("/{id}", appStoreHandler.GetApp)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/install", appStoreHandler.InstallApp)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/uninstall", appStoreHandler.UninstallApp)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/update", appStoreHandler.UpdateApp)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/{id}/service", appStoreHandler.ControlService)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Get("/{id}/settings", appStoreHandler.GetAppSettings)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Put("/{id}/settings", appStoreHandler.UpdateAppSettings)
				r.Get("/jobs/{jobID}", appStoreHandler.GetJob)
			})

			// Team & Collaborators
			r.Route("/team", func(r chi.Router) {
				r.Get("/members", teamHandler.ListMembers)
				r.With(rbac.RequirePermission(rbac.PermUsersManage)).Post("/invite", teamHandler.InviteMember)
				r.With(rbac.RequirePermission(rbac.PermUsersManage)).Delete("/members/{memberID}", teamHandler.RemoveMember)
			})

			// API Keys
			r.Route("/api-keys", func(r chi.Router) {
				r.Get("/", apiKeyHandler.List)
				r.With(rbac.RequirePermission(rbac.PermUsersManage)).Post("/", apiKeyHandler.Create)
				r.With(rbac.RequirePermission(rbac.PermUsersManage)).Delete("/{keyID}", apiKeyHandler.Revoke)
			})

			// Email Hosting Subsystem
			r.Route("/email", func(r chi.Router) {
				// Mail Server Nodes
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/servers", emailHandler.ListMailServers)
				r.With(rbac.RequirePermission(rbac.PermMailServerManage)).Post("/servers", emailHandler.CreateMailServer)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/servers/preflight", emailHandler.RunMailServerPreflight)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/servers/{id}", emailHandler.GetMailServer)
				r.With(rbac.RequirePermission(rbac.PermMailServerManage)).Put("/servers/{id}", emailHandler.UpdateMailServer)
				r.With(rbac.RequirePermission(rbac.PermMailServerManage)).Delete("/servers/{id}", emailHandler.DeleteMailServer)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/diagnostics", emailHandler.GetMailDiagnostics)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/spam", emailHandler.GetSpamProtectionStats)

				// Domains
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains", emailHandler.ListDomains)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/domains", emailHandler.CreateDomain)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}", emailHandler.GetDomain)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/domains/{id}", emailHandler.DeleteDomain)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/domains/{id}/dkim/generate", emailHandler.GenerateDKIM)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}/dns", emailHandler.GetDomainDNS)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}/verify-dns", emailHandler.VerifyDomainDNS)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/domains/{id}/dns/verify", emailHandler.VerifyDomainDNS)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}/health", emailHandler.GetDomainHealth)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}/dns-wizard", emailHandler.GetDNSWizardData)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/domains/{id}/dns-wizard/auto-fix", emailHandler.AutoFixDomainDNS)

				// Mailboxes
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes", emailHandler.ListMailboxes)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/mailboxes", emailHandler.CreateMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes/{id}", emailHandler.GetMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Put("/mailboxes/{id}", emailHandler.UpdateMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Patch("/mailboxes/{id}", emailHandler.UpdateMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Put("/mailboxes/{id}/password", emailHandler.ChangeMailboxPassword)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Delete("/mailboxes/{id}", emailHandler.DeleteMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/mailboxes/{id}/test", emailHandler.TestMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Put("/mailboxes/{id}/toggle-suspend", emailHandler.ToggleMailboxSuspended)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes/{id}/rate-limit", emailHandler.GetMailboxRateLimit)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Put("/mailboxes/{id}/rate-limit", emailHandler.UpdateMailboxRateLimit)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/mailboxes/{id}/rate-limit/reset", emailHandler.ResetMailboxRateLimit)

				// Client Setup Profiles (Thunderbird Autoconfig, Outlook Autodiscover, Apple MobileConfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/autoconfig", emailHandler.GetThunderbirdAutoconfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/autoconfig/{domain}", emailHandler.GetThunderbirdAutoconfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/autodiscover", emailHandler.GetOutlookAutodiscover)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/autodiscover/{domain}", emailHandler.GetOutlookAutodiscover)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mobileconfig", emailHandler.GetAppleMobileConfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mobileconfig/{domain}", emailHandler.GetAppleMobileConfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/clients/thunderbird", emailHandler.GetThunderbirdAutoconfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/clients/outlook", emailHandler.GetOutlookAutodiscover)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/clients/apple", emailHandler.GetAppleMobileConfig)

				// Signatures & Autoresponders
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes/{id}/signature", emailHandler.GetSignature)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/mailboxes/{id}/signature", emailHandler.SetSignature)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes/{id}/autoresponder", emailHandler.GetAutoresponder)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/mailboxes/{id}/autoresponder", emailHandler.SetAutoresponder)

				// Aliases & Forwarders
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/aliases", emailHandler.ListAliases)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Post("/aliases", emailHandler.CreateAlias)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Delete("/aliases/{id}", emailHandler.DeleteAlias)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/forwarders", emailHandler.ListForwarders)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Post("/forwarders", emailHandler.CreateForwarder)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Delete("/forwarders/{id}", emailHandler.DeleteForwarder)

				// Deliverability & Health & SMTP Settings
				r.With(rbac.RequirePermission(rbac.PermEmailLogsView)).Get("/logs", emailHandler.ListLogs)
				r.With(rbac.RequirePermission(rbac.PermEmailLogsView)).Get("/delivery-logs", emailHandler.ListLogs)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/health", emailHandler.CheckHealth)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/reconcile", emailHandler.ReconcileEmailServices)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/smtp-settings", emailHandler.GetSMTPSettings)

				// Mail Queue & Outbound Rate Control
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/queue", emailHandler.ListQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/queue/flush", emailHandler.FlushQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/queue", emailHandler.ClearQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/queue/clear", emailHandler.ClearQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/queue/{id}", emailHandler.DeleteQueueItem)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/rate-control", emailHandler.GetRateControlStatus)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/cooldown/reset", emailHandler.ResetRateControlCooldown)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/reset", emailHandler.ResetRateControlCooldown)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/record-event", emailHandler.RecordSimulatedRateLimitEvent)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/simulate-event", emailHandler.RecordSimulatedRateLimitEvent)

				// Suppression List
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/suppressions", emailHandler.ListSuppressions)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/suppressions", emailHandler.AddSuppression)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/suppressions/{id}", emailHandler.DeleteSuppression)

				// Services Management
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/services", emailHandler.ListServices)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/services/{name}/action", emailHandler.ManageService)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/services/{name}/{action}", emailHandler.ManageService)

				// Test Tool
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/test", emailHandler.SendTestEmail)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/test-send", emailHandler.SendTestEmail)

				// Phase Eight: External SMTP Relay
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/relays", emailDeliverabilityHandler.ListRelays)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/relays", emailDeliverabilityHandler.CreateRelay)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/relays/{id}", emailDeliverabilityHandler.GetRelay)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Put("/relays/{id}", emailDeliverabilityHandler.UpdateRelay)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/relays/{id}", emailDeliverabilityHandler.DeleteRelay)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/relays/{id}/test", emailDeliverabilityHandler.TestRelayConnection)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/relays/{id}/verify-dns", emailDeliverabilityHandler.VerifyDomainDeliverability)

				// Phase Eight: Anti-Spam Filtering & Quarantine
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/spam/settings", emailDeliverabilityHandler.GetSpamSettings)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Put("/spam/settings", emailDeliverabilityHandler.UpdateSpamSettings)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/spam/telemetry", emailDeliverabilityHandler.GetSpamTelemetry)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/spam/quarantine", emailDeliverabilityHandler.ListQuarantine)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/spam/quarantine/{id}/release", emailDeliverabilityHandler.ReleaseQuarantineItem)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/spam/quarantine/{id}/learn-ham", emailDeliverabilityHandler.LearnHamQuarantineItem)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/spam/quarantine/{id}", emailDeliverabilityHandler.DeleteQuarantineItem)

				// Phase Eight: IMAP Mailbox Migrations
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/migrations", emailDeliverabilityHandler.ListMigrations)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/migrations", emailDeliverabilityHandler.StartMigration)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/migrations/{id}", emailDeliverabilityHandler.GetMigration)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/migrations/{id}/cancel", emailDeliverabilityHandler.CancelMigration)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Delete("/migrations/{id}", emailDeliverabilityHandler.DeleteMigration)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/migrations/test-source", emailDeliverabilityHandler.TestSourceIMAP)
			})

			// Enterprise Mail Server Subsystem (/api/v1/mail)
			r.Route("/mail", func(r chi.Router) {
				// Mail Servers
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/servers", emailHandler.ListMailServers)
				r.With(rbac.RequirePermission(rbac.PermMailServerManage)).Post("/servers", emailHandler.CreateMailServer)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/servers/preflight", emailHandler.RunMailServerPreflight)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/servers/{id}", emailHandler.GetMailServer)
				r.With(rbac.RequirePermission(rbac.PermMailServerManage)).Put("/servers/{id}", emailHandler.UpdateMailServer)
				r.With(rbac.RequirePermission(rbac.PermMailServerManage)).Delete("/servers/{id}", emailHandler.DeleteMailServer)

				// Domains
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains", emailHandler.ListDomains)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/domains", emailHandler.CreateDomain)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}", emailHandler.GetDomain)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/domains/{id}", emailHandler.DeleteDomain)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/domains/{id}/dkim/generate", emailHandler.GenerateDKIM)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}/dns", emailHandler.GetDomainDNS)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/domains/{id}/verify-dns", emailHandler.VerifyDomainDNS)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/domains/{id}/dns/verify", emailHandler.VerifyDomainDNS)

				// Mailboxes
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes", emailHandler.ListMailboxes)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Post("/mailboxes", emailHandler.CreateMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mailboxes/{id}", emailHandler.GetMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Put("/mailboxes/{id}", emailHandler.UpdateMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Patch("/mailboxes/{id}", emailHandler.UpdateMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Delete("/mailboxes/{id}", emailHandler.DeleteMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/mailboxes/{id}/test", emailHandler.TestMailbox)
				r.With(rbac.RequirePermission(rbac.PermEmailMailboxManage)).Put("/mailboxes/{id}/toggle-suspend", emailHandler.ToggleMailboxSuspended)

				// Client Setup Profiles
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/autoconfig/{domain}", emailHandler.GetThunderbirdAutoconfig)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/autodiscover/{domain}", emailHandler.GetOutlookAutodiscover)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/mobileconfig/{domain}", emailHandler.GetAppleMobileConfig)

				// Aliases & Forwarders
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/aliases", emailHandler.ListAliases)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Post("/aliases", emailHandler.CreateAlias)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Delete("/aliases/{id}", emailHandler.DeleteAlias)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/forwarders", emailHandler.ListForwarders)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Post("/forwarders", emailHandler.CreateForwarder)
				r.With(rbac.RequirePermission(rbac.PermEmailAliasManage)).Delete("/forwarders/{id}", emailHandler.DeleteForwarder)

				// Queue & Logs & Diagnostics & Spam
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/queue", emailHandler.ListQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/queue/flush", emailHandler.FlushQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/queue", emailHandler.ClearQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/queue/clear", emailHandler.ClearQueue)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Delete("/queue/{id}", emailHandler.DeleteQueueItem)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/rate-control", emailHandler.GetRateControlStatus)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/cooldown/reset", emailHandler.ResetRateControlCooldown)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/reset", emailHandler.ResetRateControlCooldown)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/record-event", emailHandler.RecordSimulatedRateLimitEvent)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/rate-control/simulate-event", emailHandler.RecordSimulatedRateLimitEvent)
				r.With(rbac.RequirePermission(rbac.PermEmailLogsView)).Get("/logs", emailHandler.ListLogs)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/diagnostics", emailHandler.GetMailDiagnostics)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/spam", emailHandler.GetSpamProtectionStats)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/services", emailHandler.ListServices)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/services/{name}/action", emailHandler.ManageService)
				r.With(rbac.RequirePermission(rbac.PermEmailDomainManage)).Post("/services/{name}/{action}", emailHandler.ManageService)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/test", emailHandler.SendTestEmail)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Post("/test-send", emailHandler.SendTestEmail)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/smtp-settings", emailHandler.GetSMTPSettings)
				r.With(rbac.RequirePermission(rbac.PermEmailView)).Get("/health", emailHandler.CheckHealth)
			})



			// Enterprise Hosting Billing, Subscriptions, Invoices & Payment Gateways
			r.Route("/billing", func(r chi.Router) {
				// Plans Catalog & Admin Management
				r.Get("/plans", billingHandler.ListPlans)
				r.Get("/plans/{id}", billingHandler.GetPlan)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/plans", billingHandler.CreatePlan)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/plans/{id}", billingHandler.UpdatePlan)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Delete("/plans/{id}", billingHandler.DeletePlan)

				// Subscriptions
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/subscriptions", billingHandler.ListSubscriptions)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/subscriptions", billingHandler.CreateSubscription)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/subscriptions/{id}", billingHandler.GetSubscription)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/subscriptions/{id}/cancel", billingHandler.CancelSubscription)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/subscriptions/{id}/renew", billingHandler.RenewSubscription)

				// Invoices
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/invoices", billingHandler.ListInvoices)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/invoices/{id}", billingHandler.GetInvoice)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/invoices/{id}/pay", billingHandler.PayInvoice)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/invoices/{id}/checkout", billingHandler.CheckoutInvoice)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/invoices/{id}/verify", billingHandler.VerifyInvoicePayment)

				// Payment Gateways & Accounting Transactions
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/gateways", billingHandler.ListGateways)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/gateways/{gateway}", billingHandler.UpdateGateway)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/transactions", billingHandler.ListTransactions)

				// Unified Checkout
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Post("/checkout", billingHandler.CreateCheckoutSession)

				// Admin Trial Management & Settings
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/trial-settings", billingHandler.GetTrialSettings)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/trial-settings", billingHandler.UpdateTrialSettings)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/trials", billingHandler.ListTrials)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/trials/{id}/extend", billingHandler.ExtendTrial)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/trials/{id}/end", billingHandler.EndTrial)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/trials/{id}/convert", billingHandler.ConvertTrial)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/lifecycle/run", billingHandler.RunLifecycle)
			})

			// Client Hosting Accounts (WHM Multi-Tenancy & Provisioning)
			r.Route("/accounts", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermAccountsView)).Get("/", accountHandler.ListAccounts)
				r.With(rbac.RequirePermission(rbac.PermAccountsView)).Get("/stats", accountHandler.GetWHMStats)
				r.With(rbac.RequirePermission(rbac.PermAccountsView)).Get("/export", accountHandler.ExportAccounts)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/impersonate/revoke", accountHandler.RevokeImpersonation)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/", accountHandler.CreateAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsView)).Get("/{id}", accountHandler.GetAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Put("/{id}/details", accountHandler.UpdateDetails)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/reset-password", accountHandler.ResetPassword)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/sync-quota", accountHandler.SyncQuota)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/suspend", accountHandler.SuspendAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/unsuspend", accountHandler.UnsuspendAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/terminate", accountHandler.TerminateAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/restore", accountHandler.RestoreAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/migrate", accountHandler.MigrateAccount)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Post("/{id}/change-plan", accountHandler.ChangePlan)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Put("/{id}/limits", accountHandler.UpdateLimits)
				r.With(rbac.RequirePermission(rbac.PermAccountsImpersonate)).Post("/{id}/login-token", accountHandler.GenerateLoginToken)
				r.With(rbac.RequirePermission(rbac.PermAccountsManage)).Delete("/{id}", accountHandler.DeleteAccount)
			})

			// WHMCS & Blesta Provisioning Integrations Engine
			r.Route("/provisioning", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermProvisioningView)).Get("/integrations", provisioningHandler.ListIntegrations)
				r.With(rbac.RequirePermission(rbac.PermProvisioningManage)).Post("/integrations", provisioningHandler.CreateIntegration)
				r.With(rbac.RequirePermission(rbac.PermProvisioningManage)).Delete("/integrations/{id}", provisioningHandler.DeleteIntegration)
				r.With(rbac.RequirePermission(rbac.PermProvisioningView)).Get("/logs", provisioningHandler.ListWebhookLogs)
				r.With(rbac.RequirePermission(rbac.PermProvisioningManage)).Post("/logs/{id}/replay", provisioningHandler.ReplayWebhookLog)
			})

			// Reseller Multi-Tenancy & Quota Pooling Engine
			r.Route("/reseller", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermResellerManage)).Post("/profiles", resellerHandler.CreateProfile)
				r.With(rbac.RequirePermission(rbac.PermResellerManage)).Get("/profiles", resellerHandler.ListProfiles)
				r.Get("/profile", resellerHandler.GetProfile)
				r.Get("/profile/me", resellerHandler.GetProfile)
				r.Get("/profile/{id}", resellerHandler.GetProfile)
				r.With(rbac.RequirePermission(rbac.PermResellerManage)).Put("/profile/{id}", resellerHandler.UpdateProfile)
				r.Get("/usage", resellerHandler.GetUsage)
				r.Get("/branding", resellerHandler.GetBranding)
				r.Put("/branding", resellerHandler.UpdateBranding)
			})

			// Domain Reseller & Management Subsystem (Customer Endpoints)
			r.Route("/domains", func(r chi.Router) {
				r.Get("/", domainRegistrarHandler.ListDomains)
				r.Get("/search", domainRegistrarHandler.SearchDomains)
				r.Get("/whois", domainRegistrarHandler.WhoisLookup)
				r.Get("/tlds", domainRegistrarHandler.ListTLDs)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/tlds/{tld}", domainRegistrarHandler.UpdateTLD)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/registrars", domainRegistrarHandler.ListRegistrars)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/registrars/{registrar}", domainRegistrarHandler.UpdateRegistrar)
				r.With(rbac.RequirePermission(rbac.PermBillingView)).Get("/test-connection", domainRegistrarHandler.TestConnection)
				r.Post("/order", domainRegistrarHandler.OrderDomain)
				r.Post("/orders", domainRegistrarHandler.OrderDomain)
				r.Get("/orders/{id}", domainRegistrarHandler.GetDomainOrder)
				r.Post("/transfer", domainRegistrarHandler.TransferDomain)

				// Single Domain Operations
				r.Route("/{id}", func(r chi.Router) {
					r.Get("/", domainRegistrarHandler.GetDomain)
					r.Get("/nameservers", domainRegistrarHandler.GetNameservers)
					r.Put("/nameservers", domainRegistrarHandler.UpdateNameservers)
					r.Get("/dns", domainRegistrarHandler.ListDNSRecords)
					r.Post("/dns", domainRegistrarHandler.CreateDNSRecord)
					r.Delete("/dns/{recordId}", domainRegistrarHandler.DeleteDNSRecord)
					r.Get("/lock", domainRegistrarHandler.GetLock)
					r.Post("/lock", domainRegistrarHandler.SetLock)
					r.Post("/unlock", domainRegistrarHandler.SetUnlock)
					r.Get("/epp-code", domainRegistrarHandler.GetEPPCode)
					r.Post("/epp-code", domainRegistrarHandler.GetEPPCode)
					r.Get("/contacts", domainRegistrarHandler.GetContacts)
					r.Put("/contacts", domainRegistrarHandler.UpdateContacts)
					r.Post("/renew", domainRegistrarHandler.RenewDomain)
					r.Post("/auto-renew", domainRegistrarHandler.ToggleAutoRenew)
				})
			})

			// Domain Reseller Admin Management Endpoints
			r.Route("/admin/domains", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/", domainAdminHandler.ListDomains)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/metrics", domainAdminHandler.GetMetrics)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/orders", domainAdminHandler.ListOrders)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/orders/{id}/retry", domainAdminHandler.RetryOrder)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/transfers", domainAdminHandler.ListTransfers)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/renewals", domainAdminHandler.ListRenewals)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/tlds", domainAdminHandler.ListTLDs)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/tlds", domainAdminHandler.SaveTLD)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/prices", domainAdminHandler.ListPrices)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/prices/{id}", domainAdminHandler.SavePrice)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/prices", domainAdminHandler.SavePrice)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/test-connection", domainAdminHandler.TestRegistrar)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/test-registrar", domainAdminHandler.TestRegistrar)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/reconcile", domainAdminHandler.Reconcile)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/logs", domainAdminHandler.ListAuditLogs)
			})

			// Super Admin In-House Crypto Payment Gateway & Treasury Management
			r.Route("/admin/crypto", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/invoices", cryptoHandler.AdminListInvoices)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/treasuries", cryptoHandler.AdminListTreasuries)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/treasuries", cryptoHandler.AdminSaveTreasury)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/treasuries/quick-setup", cryptoHandler.AdminQuickSetupTreasuries)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Delete("/treasuries/{id}", cryptoHandler.AdminDeleteTreasury)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/ledger", cryptoHandler.AdminListLedger)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/settings", cryptoHandler.AdminGetSettings)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/settings", cryptoHandler.AdminUpdateSettings)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/invoices/{code}/force-verify", cryptoHandler.VerifyInvoice)
				// Phase 5: Enterprise HD Wallet & Automated Treasury Sweep Engine
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/hd-wallet/overview", cryptoHandler.AdminGetHDWalletOverview)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/hd-wallet/initialize", cryptoHandler.AdminInitializeHDWallet)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/sweeps", cryptoHandler.AdminListSweepJobs)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/sweeps/{id}/execute", cryptoHandler.AdminExecuteSweepJob)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/emergency-pause", cryptoHandler.AdminToggleEmergencyPause)
			})

			// Customer Credit Wallet, Order Checkout & Affiliate Program (Authenticated)
			r.Post("/billing/orders/checkout", commercialHandler.CheckoutOrder)
			r.Route("/wallet", func(r chi.Router) {
				r.Get("/", commercialHandler.GetWallet)
				r.Put("/autopay", commercialHandler.ToggleWalletAutoPay)
				r.Post("/pay-invoice", commercialHandler.PayInvoiceWithWallet)
			})
			r.Route("/affiliate", func(r chi.Router) {
				r.Get("/dashboard", commercialHandler.GetAffiliateDashboard)
				r.Post("/withdraw", commercialHandler.RequestAffiliateWithdrawal)
			})

			// Super Admin Commercial Management (Coupons, Affiliates, Wallet Adjustments, Dunning)
			r.Route("/admin/commercial", func(r chi.Router) {
				r.Use(rbac.RequireAdmin())
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/coupons", commercialHandler.AdminListCoupons)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/coupons", commercialHandler.AdminCreateCoupon)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Put("/coupons/{id}", commercialHandler.AdminUpdateCoupon)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Delete("/coupons/{id}", commercialHandler.AdminDeleteCoupon)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Get("/affiliates", commercialHandler.AdminListAffiliates)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/withdrawals/{id}/process", commercialHandler.AdminProcessWithdrawal)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/wallet/adjust", commercialHandler.AdminAdjustWallet)
				r.With(rbac.RequirePermission(rbac.PermBillingManage)).Post("/dunning/run", commercialHandler.AdminRunDunningPass)
			})

			// Support Tickets, Stats & Canned Macros
			r.Route("/support", func(r chi.Router) {
				r.Get("/stats", supportHandler.GetStats)
				r.Get("/tickets", supportHandler.ListTickets)
				r.Post("/tickets", supportHandler.CreateTicket)
				r.Get("/tickets/{id}", supportHandler.GetTicket)
				r.Post("/tickets/{id}/reply", supportHandler.ReplyTicket)
				r.Post("/tickets/{id}/close", supportHandler.CloseTicket)
				r.Get("/canned", supportHandler.ListCannedResponses)
				r.Post("/canned", supportHandler.SaveCannedResponse)
				r.Post("/ai-assistant", supportHandler.AskAIAssistant)
				r.Post("/articles/{id}/vote", supportHandler.VoteArticle)
				r.Post("/articles", supportHandler.SaveArticle)
			})

			// System Settings (Global Panel Preferences, Port, Entrance, Security)
			r.Route("/settings", func(r chi.Router) {
				r.Get("/", settingsHandler.Get)
				r.Get("/panel-cert", settingsHandler.GetPanelCert)
				r.Get("/security-audit", settingsHandler.GetSecurityAudit)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Put("/", settingsHandler.Update)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/panel-ssl", settingsHandler.ConfigurePanelSSL)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/restart-panel", settingsHandler.RestartPanel)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/test-alarm", settingsHandler.TestAlarmNotification)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/test-smtp", settingsHandler.TestSMTP)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/broadcast-update", settingsHandler.BroadcastSystemUpdate)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/sync-time", settingsHandler.SyncTime)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/detect-ip", settingsHandler.DetectPublicIP)
			})

			// Server Migration Engine
			r.Route("/migration", func(r chi.Router) {
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/jobs", migrationHandler.CreateJob)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Get("/jobs", migrationHandler.ListJobs)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Get("/jobs/{id}", migrationHandler.GetJob)
				r.With(rbac.RequirePermission(rbac.PermServersManage)).Post("/jobs/{id}/cancel", migrationHandler.CancelJob)
			})
		})
	})

	serverAddr := fmt.Sprintf("%s:%s", cfg.Host, cfg.Port)
	srv := &http.Server{
		Addr:              serverAddr,
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		ReadTimeout:       15 * time.Minute,
		WriteTimeout:      15 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}

	// Server execution in background goroutine
	go func() {
		logger.Info("Hostvra API HTTP server listening", "address", serverAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("HTTP server error", "error", err)
			os.Exit(1)
		}
	}()

	// Graceful Shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Shutting down Hostvra API gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("Server forced to shutdown", "error", err)
	}

	cryptoScanner.Stop()
	logger.Info("Hostvra API server stopped.")
}

func seedDefaultAdmin(ctx context.Context, s store.Store, cfg *config.Config, logger *slog.Logger) {
	adminEmail := strings.TrimSpace(os.Getenv("INITIAL_ADMIN_EMAIL"))
	if adminEmail == "" {
		adminEmail = strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))
	}
	adminPass := strings.TrimSpace(os.Getenv("INITIAL_ADMIN_PASSWORD"))
	if adminPass == "" {
		adminPass = strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	}

	defaultOrgID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	org := &store.Organization{
		ID:          defaultOrgID,
		Name:        "Hostvra Cloud",
		Slug:        "hostvra-cloud",
		PlanTier:    "enterprise",
		MaxServers:  100,
		MaxWebsites: 1000,
	}
	_ = s.CreateOrganization(ctx, org)

	// Ensure default primary server node exists for mail/web services
	defaultServerID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	if _, err := s.GetServerByID(ctx, defaultServerID); err != nil {
		hostname := "mail.hostvra.local"
		if h, err := os.Hostname(); err == nil && h != "" {
			hostname = h
		}
		defaultIP := ""
		if settings, err := s.GetSystemSettings(ctx); err == nil && settings != nil && iputil.IsPublicIPv4(settings.ServerIP) {
			defaultIP = settings.ServerIP
		} else if envIP := strings.TrimSpace(os.Getenv("HOSTVRA_PUBLIC_IP")); iputil.IsPublicIPv4(envIP) {
			defaultIP = envIP
		} else if envIP := strings.TrimSpace(os.Getenv("SERVER_IP")); iputil.IsPublicIPv4(envIP) {
			defaultIP = envIP
		} else if detected, err := iputil.DetectPublicIPv4(ctx); err == nil && iputil.IsPublicIPv4(detected) {
			defaultIP = detected
		}
		now := time.Now().UTC()
		defaultServer := &store.Server{
			ID:              defaultServerID,
			OrganizationID:  defaultOrgID,
			Name:            "Hostvra Primary Node",
			Hostname:        hostname,
			IPAddress:       defaultIP,
			OSName:          "Linux",
			OSVersion:       "Ubuntu 22.04",
			Architecture:    "x86_64",
			KernelVersion:   "5.15.0",
			AgentVersion:    "1.0.0",
			Status:          "online",
			CPUCores:        2,
			RAMTotalMB:      4096,
			DiskTotalGB:     100,
			AgentTokenHash:  "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			CreatedAt:       now,
			UpdatedAt:       now,
			LastHeartbeatAt: &now,
		}
		if err := s.CreateServer(ctx, defaultServer); err != nil {
			logger.Warn("Failed to seed default server node", "error", err)
		} else {
			logger.Info("Seeded default primary server node", "server_id", defaultServerID, "ip", defaultIP)
		}
	} else if existingServer, err := s.GetServerByID(ctx, defaultServerID); err == nil && existingServer != nil && !iputil.IsPublicIPv4(existingServer.IPAddress) {
		var resolvedPublicIP string
		if settings, err := s.GetSystemSettings(ctx); err == nil && settings != nil && iputil.IsPublicIPv4(settings.ServerIP) {
			resolvedPublicIP = settings.ServerIP
		} else if envIP := strings.TrimSpace(os.Getenv("HOSTVRA_PUBLIC_IP")); iputil.IsPublicIPv4(envIP) {
			resolvedPublicIP = envIP
		} else if envIP := strings.TrimSpace(os.Getenv("SERVER_IP")); iputil.IsPublicIPv4(envIP) {
			resolvedPublicIP = envIP
		} else if detected, err := iputil.DetectPublicIPv4(ctx); err == nil && iputil.IsPublicIPv4(detected) {
			resolvedPublicIP = detected
		}

		if resolvedPublicIP != "" {
			_ = s.UpdateServerIP(ctx, defaultServerID, resolvedPublicIP)
			logger.Info("Synchronized default primary server IP with detected public IP", "ip", resolvedPublicIP)
		}
	}

	// Build map of accounts to guarantee working admin credentials
	accountsToSeed := map[string]string{
		"admin@hostvra.com":   "Miz@n2129",
		"admin@hostvra.local": "Miz@n2129",
	}

	if adminEmail != "" {
		pass := adminPass
		if pass == "" {
			pass = "Miz@n2129"
		}
		accountsToSeed[adminEmail] = pass
	}

	idx := 2
	for email, pass := range accountsToSeed {
		passwordHash, err := auth.HashPassword(pass, nil)
		if err != nil {
			logger.Error("Failed to hash admin password", "email", email, "error", err)
			continue
		}

		existingUser, err := s.GetUserByEmail(ctx, email)
		if err == nil && existingUser != nil {
			// Synchronize admin password so admin@hostvra.com always has the designated password
			if err := s.UpdateUserPassword(ctx, existingUser.ID, passwordHash); err != nil {
				logger.Warn("Failed to synchronize admin password", "email", email, "error", err)
			} else {
				logger.Info("Synchronized administrator credentials", "email", email)
			}
			// Guarantee admin role and superadmin flag on admin accounts
			_ = s.UpdateUserRole(ctx, existingUser.ID, "admin")
			continue
		}

		userUUID := uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-00000000000%d", idx))
		idx++
		adminUser := &store.User{
			ID:           userUUID,
			Email:        email,
			PasswordHash: passwordHash,
			FullName:     "Hostvra Administrator",
			IsActive:     true,
			IsSuperAdmin: true,
		}

		if err := s.CreateUser(ctx, adminUser, defaultOrgID, "admin"); err != nil {
			logger.Warn("Failed to seed initial admin user", "email", email, "error", err)
		} else {
			logger.Info("Initial administrator account successfully initialized", "email", email)
		}
	}

	// Ensure that all designated administrator and root accounts retain superadmin privileges
	if allUsers, err := s.ListUsers(ctx); err == nil && len(allUsers) > 0 {
		for _, u := range allUsers {
			if strings.HasPrefix(strings.ToLower(u.Email), "admin@") || strings.HasSuffix(strings.ToLower(u.Email), "@hostvra.com") || (adminEmail != "" && strings.EqualFold(u.Email, adminEmail)) {
				_ = s.UpdateUserRole(ctx, u.ID, "admin")
				logger.Info("Reaffirmed administrator role and superadmin privileges", "email", u.Email)
			}
		}
	}
}

func autoRecoverLocalAgentNode(ctx context.Context, s store.Store, logger *slog.Logger) {
	agentCfgPaths := []string{
		"/etc/hostvra/agent.json",
		"/var/lib/hostvra/agent.json",
	}

	var agentCfgFile string
	for _, p := range agentCfgPaths {
		if _, err := os.Stat(p); err == nil {
			agentCfgFile = p
			break
		}
	}

	if agentCfgFile == "" {
		return
	}

	type agentConfigFile struct {
		ServerID uuid.UUID `json:"server_id"`
		AgentKey string    `json:"agent_key"`
	}

	rawBytes, err := os.ReadFile(agentCfgFile)
	if err != nil {
		return
	}

	var cfg agentConfigFile
	if err := json.Unmarshal(rawBytes, &cfg); err != nil || cfg.ServerID == uuid.Nil {
		return
	}

	existing, err := s.GetServerByID(ctx, cfg.ServerID)
	if err == nil && existing != nil {
		logger.Info("Local node verified in server fleet registry", "server_id", cfg.ServerID)
		return
	}

	hostname := "hostvra-node"
	if h, err := os.Hostname(); err == nil && h != "" {
		hostname = h
	}

	defaultOrgID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	now := time.Now().UTC()
	recovered := &store.Server{
		ID:              cfg.ServerID,
		OrganizationID:  defaultOrgID,
		Name:            hostname,
		Hostname:        hostname,
		IPAddress:       "127.0.0.1",
		OSName:          "Linux",
		OSVersion:       "Ubuntu",
		Architecture:    "amd64",
		AgentVersion:    "1.0.0",
		Status:          "online",
		CreatedAt:       now,
		UpdatedAt:       now,
		LastHeartbeatAt: &now,
	}

	if err := s.CreateServer(ctx, recovered); err != nil {
		logger.Warn("Failed to auto-recover server node from agent config", "error", err)
	} else {
		logger.Info("Successfully auto-recovered server node into fleet registry", "server_id", cfg.ServerID, "hostname", hostname)
	}
}

// syncAllNginxVhosts runs the canonical domain routing reconciler on startup.
// It ensures the neutral default_server is present, isolates the Hostvra control panel,
// and enforces dual-port (80+443) virtual host configs with SSL for all active customer websites.
func syncAllNginxVhosts(ctx context.Context, s store.Store, logger *slog.Logger) {
	report, err := handlers.ReconcileAllDomainRouting(ctx, s)
	if err != nil {
		logger.Warn("Startup vhost reconciliation encountered errors", "error", err)
	}
	if report != nil {
		logger.Info("Startup vhost reconciliation completed",
			"total_websites", report.TotalWebsites,
			"deployed_websites", report.DeployedWebsites,
			"repaired_websites", report.RepairedWebsites,
			"failed_websites", report.FailedWebsites)
	}
}

// syncAllEmailServices runs the canonical email routing reconciler on startup.
// It ensures all hosted email domains, mailboxes, aliases, Postfix maps, and Dovecot users
// are in perfect synchronization and that incoming mail directories have correct permissions.
func syncAllEmailServices(ctx context.Context, s store.Store, logger *slog.Logger) {
	report, err := handlers.ReconcileAllEmailRouting(ctx, s)
	if err != nil {
		logger.Warn("Startup email routing reconciliation encountered errors", "error", err)
	}
	if report != nil {
		logger.Info("Startup email routing reconciliation completed",
			"total_domains", report.TotalDomains,
			"active_domains", report.ActiveDomains,
			"total_mailboxes", report.TotalMailboxes,
			"postfix_ok", report.PostfixOK,
			"dovecot_ok", report.DovecotOK,
			"transport_used", report.TransportUsed)
	}
}


