package main

import (
	"context"
	"database/sql"
	"errors"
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

	"careerpilot/internal/auth"
	"careerpilot/internal/discovery"
	"careerpilot/internal/interview"
	"careerpilot/internal/jobs"
	"careerpilot/internal/platform/gemini"
	"careerpilot/internal/platform/httpserver"
	"careerpilot/internal/platform/linkedin"
	"careerpilot/internal/profile"
	"careerpilot/internal/resume"
	"careerpilot/internal/tracker"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		// Driver configuration errors may contain the connection string.
		return errors.New("invalid PostgreSQL connection configuration")
	}
	defer db.Close()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	publicOrigin := os.Getenv("PUBLIC_ORIGIN")
	if publicOrigin != "" {
		origin, err := url.Parse(publicOrigin)
		if err != nil || origin.Scheme != "https" || origin.Hostname() == "" ||
			publicOrigin != "https://"+origin.Host {
			return errors.New("PUBLIC_ORIGIN must be an HTTPS origin without a trailing slash")
		}
	}
	account, err := auth.New(db, publicOrigin)
	if err != nil {
		return fmt.Errorf("initialize authentication: %w", err)
	}
	mux := http.NewServeMux()
	account.RegisterRoutes(mux)
	linkedinClient, err := linkedin.New(os.Getenv("LINKEDIN_CLIENT_ID"), os.Getenv("LINKEDIN_CLIENT_SECRET"), os.Getenv("LINKEDIN_REDIRECT_URL"), publicOrigin)
	if err != nil {
		return err
	}
	if linkedinClient == nil {
		account.RegisterLinkedIn(mux, nil)
	} else {
		account.RegisterLinkedIn(mux, linkedinClient)
	}
	resumes := resume.New(db)
	mux.HandleFunc("POST /api/v1/resumes", account.RequireSessionMutation(resumes.Upload))
	mux.HandleFunc("GET /api/v1/resumes", account.RequireSession(resumes.List))
	mux.HandleFunc("GET /api/v1/resumes/{id}", account.RequireSession(resumes.Get))
	mux.HandleFunc("GET /api/v1/resumes/{id}/review", account.RequireSession(resumes.Review))
	geminiKey := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	model, err := gemini.New(geminiKey, os.Getenv("GEMINI_MODEL"))
	if err != nil {
		return err
	}
	profiles := profile.New(db, model)
	mux.HandleFunc("GET /api/v1/profile", account.RequireSession(profiles.Get))
	mux.HandleFunc("POST /api/v1/profile/linkedin/export", account.RequireSessionMutation(profiles.ImportLinkedIn))
	mux.HandleFunc("POST /api/v1/profile/linkedin/export/{id}/confirm", account.RequireSessionMutation(profiles.ConfirmLinkedIn))
	mux.HandleFunc("GET /api/v1/profile/experience", account.RequireSession(profiles.Experience))
	mux.HandleFunc("PUT /api/v1/profile/experience", account.RequireSessionMutation(profiles.SetExperience))
	mux.HandleFunc("GET /api/v1/resumes/{id}/draft", account.RequireSession(profiles.Draft))
	mux.HandleFunc("POST /api/v1/resumes/{id}/extract", account.RequireSessionMutation(profiles.Extract))
	mux.HandleFunc("POST /api/v1/resumes/{id}/confirm", account.RequireSessionMutation(profiles.Confirm))
	jobMatches := jobs.New(db, model)
	mux.HandleFunc("GET /api/v1/resumes/{id}/keywords", account.RequireSession(jobMatches.ResumeKeywords))
	mux.HandleFunc("POST /api/v1/resumes/{id}/tailor", account.RequireSessionMutation(jobMatches.Tailor))
	mux.HandleFunc("GET /api/v1/resumes/{id}/versions", account.RequireSession(jobMatches.ListVersions))
	mux.HandleFunc("POST /api/v1/resumes/{id}/versions", account.RequireSessionMutation(jobMatches.SaveVersion))
	mux.HandleFunc("GET /api/v1/resumes/{id}/versions/{versionId}", account.RequireSession(jobMatches.GetVersion))
	mux.HandleFunc("GET /api/v1/resumes/{id}/versions/{versionId}/print", account.RequireSession(jobMatches.PrintVersion))
	jobDiscovery := discovery.New(db)
	mux.HandleFunc("POST /api/v1/resume-batches", account.RequireSessionMutation(jobMatches.CreateBatch(jobDiscovery)))
	mux.HandleFunc("GET /api/v1/resume-batches", account.RequireSession(jobMatches.Batches))
	mux.HandleFunc("GET /api/v1/resume-batches/{id}", account.RequireSession(jobMatches.Batch))
	mux.HandleFunc("GET /api/v1/resume-batches/{id}/pdfs", account.RequireSession(jobMatches.DownloadBatchZIP))
	mux.HandleFunc("GET /api/v1/resumes/{id}/versions/{versionId}/pdf", account.RequireSession(jobMatches.DownloadVersionPDF))
	mux.HandleFunc("GET /api/v1/overview", account.RequireSession(jobMatches.Overview))
	mux.HandleFunc("GET /api/v1/jobs/discover", account.RequireSession(jobDiscovery.Discover))
	mux.HandleFunc("GET /api/v1/jobs", account.RequireSession(jobMatches.List))
	mux.HandleFunc("GET /api/v1/jobs/{id}", account.RequireSession(jobMatches.Get))
	mux.HandleFunc("POST /api/v1/jobs", account.RequireSessionMutation(jobMatches.Create))
	mux.HandleFunc("POST /api/v1/jobs/import", account.RequireSessionMutation(jobMatches.Import))
	mux.HandleFunc("POST /api/v1/jobs/discover/import", account.RequireSessionMutation(jobMatches.ImportDiscovered(jobDiscovery)))
	mux.HandleFunc("POST /api/v1/jobs/{id}/matches", account.RequireSessionMutation(jobMatches.Match))
	mux.HandleFunc("GET /api/v1/jobs/{id}/experience", account.RequireSession(jobMatches.Experience))
	mux.HandleFunc("GET /api/v1/jobs/{id}/roadmap", account.RequireSession(jobMatches.Roadmap))
	mux.HandleFunc("POST /api/v1/jobs/{id}/matches/manual", account.RequireSessionMutation(jobMatches.MatchManually))
	applications := tracker.New(db)
	mux.HandleFunc("GET /api/v1/applications", account.RequireSession(applications.List))
	mux.HandleFunc("PUT /api/v1/applications/{jobId}", account.RequireSessionMutation(applications.Add))
	mux.HandleFunc("PATCH /api/v1/applications/{jobId}", account.RequireSessionMutation(applications.Update))
	mux.HandleFunc("PUT /api/v1/applications/{jobId}/resume-versions/{versionId}", account.RequireSessionMutation(applications.AttachResume))
	mux.HandleFunc("PUT /api/v1/applications/{jobId}/details", account.RequireSessionMutation(applications.SaveDetails))
	practice := interview.New(db)
	mux.HandleFunc("GET /api/v1/interview/practice", account.RequireSession(practice.List))
	mux.HandleFunc("GET /api/v1/interview/practice/{id}", account.RequireSession(practice.Get))
	mux.HandleFunc("PUT /api/v1/interview/practice/{id}/answers/{index}", account.RequireSessionMutation(practice.SaveAnswer))
	mux.Handle("/", httpserver.New(db))
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	waitWorkers := jobMatches.StartBatchWorkers(workerCtx)
	defer func() { cancelWorkers(); waitWorkers() }()

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	slog.Info("HTTP server listening", "port", port, "gemini_key_set", geminiKey != "", "gemini_model", model.Model())

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.Serve(listener)
	}()

	select {
	case err := <-serverErr:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}
