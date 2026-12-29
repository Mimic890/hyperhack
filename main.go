// Command hyperhack is a lightweight blog server for one author.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // posts carry IANA zones like Europe/Moscow; the image has no zoneinfo

	"github.com/Mimic890/hyperhack/internal/auth"
	"github.com/Mimic890/hyperhack/internal/config"
	"github.com/Mimic890/hyperhack/internal/content"
	"github.com/Mimic890/hyperhack/internal/mail"
	"github.com/Mimic890/hyperhack/internal/pocketbase"
	"github.com/Mimic890/hyperhack/internal/server"
	"github.com/Mimic890/hyperhack/internal/store"
	"github.com/Mimic890/hyperhack/internal/vault"
)

// addr is fixed: the container port is mapped in docker-compose.yml.
const addr = ":8080"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("invalid config", "component", "main", "err", err)
		return 1
	}
	log := newLogger(cfg)
	mainLog := log.With("component", "main")
	mainLog.Info("starting", cfg.Summary()...)

	st, err := store.Open(cfg.DataDir, log)
	if err != nil {
		mainLog.Error("open SQLite", "err", err)
		return 1
	}
	defer func() { _ = st.Close() }()

	render := content.NewRenderer(cfg.DefaultLang)
	v := vault.New(cfg.VaultDir, render, vault.Options{
		MaxPostBytes:  cfg.MaxPostBytes,
		MaxAssetBytes: cfg.MaxAssetBytes,
		MaxObjects:    cfg.MaxObjects,
		SiteURL:       cfg.SiteURL,
		IndexNowKey:   cfg.IndexNowKey,
	}, log)
	render.ImageSize = v.ImageSize
	render.Thumb = func(key, size string) string { return server.ThumbURL(cfg.VaultDir, key, size) }

	var authSvc *auth.Service
	if cfg.AccountsEnabled() {
		authSvc = auth.New(st, pocketbase.New(cfg.PocketBaseURL, cfg.PocketBaseSUEmail, cfg.PocketBaseSUPass), mail.New(mail.Config{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, TLSName: cfg.SMTPTLSName,
			User: cfg.SMTPUser, Password: cfg.SMTPPassword, From: cfg.SMTPFrom,
		}), auth.Options{
			SiteURL: cfg.SiteURL, Secret: []byte(cfg.AuthSecret),
			TTL: cfg.SessionTTL, Renew: cfg.SessionRenew, Log: log,
		})
	}

	var ready atomic.Bool
	httpLog := log.With("component", "http")
	srv := &http.Server{
		Addr:              addr,
		Handler:           server.New(log, cfg, server.Deps{Ready: &ready, Sync: v.Sync, Index: v.Index, Store: st, SyncStats: v.Stats, Auth: authSvc, Vault: v, FlushEvery: time.Minute}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(httpLog.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	mainLog.Info("listening", "addr", addr)
	vaultCtx, stopVault := context.WithCancel(ctx)
	defer stopVault()
	vaultErr := make(chan error, 1)
	go func() { vaultErr <- v.Run(vaultCtx, &ready) }()
	go prune(vaultCtx, st, cfg.PopularDays, cfg.SearchRetentionDays, cfg.AnalyticsRetentionDays)
	if authSvc != nil {
		go runAuth(ctx, authSvc, mainLog)
	}

	code := 0
	select {
	case err := <-errc:
		mainLog.Error("server failed", "err", err)
		return 1
	case err := <-vaultErr:
		if err != nil {
			mainLog.Error("vault unavailable", "err", err)
			code = 1
		}
	case <-ctx.Done():
	}
	mainLog.Info("shutting down")
	stopVault()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		mainLog.Error("shutdown", "err", err)
		return 1
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		mainLog.Error("server failed", "err", err)
		return 1
	}
	return code
}

// auth prepares PocketBase (the users collection and rules) and runs the sweeper
// that drops expired sessions, links and unconfirmed accounts.
func runAuth(ctx context.Context, svc *auth.Service, log *slog.Logger) {
	for {
		if err := svc.Bootstrap(ctx); err == nil {
			log.Info("pocketbase ready")
			break
		} else if ctx.Err() != nil {
			return
		} else {
			log.Warn("pocketbase bootstrap failed, retrying", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
	svc.Run(ctx)
}

// maxSearches caps the search query table (SPEC → Data: bounded growth).
const maxSearches = 10000

// prune keeps the SQLite tables bounded: hourly, and once at start.
func prune(ctx context.Context, st *store.Store, popularDays, searchDays, analyticsDays int) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		now := time.Now()
		_ = st.Prune(ctx, store.Day(now.AddDate(0, 0, -searchDays)), store.Day(now.AddDate(0, 0, -popularDays)),
			store.Day(now.AddDate(0, 0, -analyticsDays)), maxSearches) // logged by store
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

// healthcheck is for the Compose healthcheck: the image has no curl.
func healthcheck() int {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1" + addr + "/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
