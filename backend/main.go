package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"crayhr/app/core"
	"crayhr/app/facades"
	"crayhr/app/modules"
	"crayhr/app/modules/career"
	"crayhr/app/modules/learning"
	"crayhr/app/modules/platform"
	"crayhr/app/modules/recruitment"
	"crayhr/bootstrap"
)

// usage: crayhr [serve|migrate|seed|bootstrap-platform]   (default serve)
func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if err := run(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run(cmd string) error {
	core.LoadDotEnv(".")
	cfg, err := core.LoadConfig()
	if err != nil {
		return err
	}
	if err := core.Init(cfg); err != nil {
		return err
	}
	defer core.CloseDB()
	modules.Install()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "migrate":
		return core.Migrate(ctx)
	case "seed":
		cfg.Seed = true
		if err := core.Migrate(ctx); err != nil {
			return err
		}
		return core.RunSeed(ctx)
	case "bootstrap-platform":
		// Production first run: plans and the platform super admin only, no demo data.
		if err := core.Migrate(ctx); err != nil {
			return err
		}
		return core.RunBootstrapPlatform(ctx)
	case "serve":
	default:
		return fmt.Errorf("unknown command %q (use serve, migrate, seed or bootstrap-platform)", cmd)
	}

	if err := core.Bootstrap(ctx); err != nil {
		return err
	}
	// Staging only, behind CAREER_DEMO_SEED=true: wire Career and Growth test data into the staging test tenant.
	if err := career.StagingDemo(ctx); err != nil {
		return fmt.Errorf("career demo data: %w", err)
	}
	bootstrap.Boot()
	platform.StartJobs(ctx)
	recruitment.StartJobs(ctx)
	learning.StartWorker(ctx)
	career.StartJobs(ctx)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           core.NewHandler(facades.Route(), cfg),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	core.Log().Info("listening", "addr", srv.Addr, "env", cfg.Env)
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		core.Log().Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
	return nil
}
