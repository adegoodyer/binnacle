// Package cli holds binnacle's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/binnacle/internal/config"
	"github.com/adegoodyer/binnacle/internal/http"
	"github.com/adegoodyer/binnacle/internal/version"
)

// shutdownTimeout is how long in-flight requests get after SIGTERM; the pod's grace period must be longer.
const shutdownTimeout = 20 * time.Second

// New returns the root command.
func New(v version.Info) *cobra.Command {
	root := &cobra.Command{
		Use:           "binnacle",
		Short:         "A self-hosted start page for a homelab",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(serveCmd(v), versionCmd(v))
	return root
}

func versionCmd(v version.Info) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the release and commit",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), v.String())
		},
	}
}

func serveCmd(v version.Info) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the web server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
			cfg, err := config.Load(os.Getenv)
			if err != nil {
				// a bad setting stops the start, naming the variable - never a half-configured server
				log.Error("config", "error", err.Error())
				fmt.Fprintln(cmd.ErrOrStderr(), "binnacle:", err)
				return err
			}
			if cfg.VersionFile != "" {
				fv, err := version.ReadFile(cfg.VersionFile)
				if err != nil {
					err = fmt.Errorf("BINNACLE_VERSION_FILE: %w", err)
					log.Error("config", "error", err.Error())
					fmt.Fprintln(cmd.ErrOrStderr(), "binnacle:", err)
					return err
				}
				v = fv
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
			defer stop()
			return serve(ctx, cfg, v, log)
		},
	}
}

func serve(ctx context.Context, cfg config.Config, v version.Info, log *slog.Logger) error {
	srv, err := http.New(http.Options{Version: v, Log: log})
	if err != nil {
		return err
	}
	hs := &nethttp.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errs := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Listen, "release", v.Release, "commit", v.Commit)
		errs <- hs.ListenAndServe()
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}

	// /readyz turns 503 first, so the endpoints drop this pod while it finishes what it has
	log.Info("shutting down")
	srv.ShutDown()
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil {
		return err
	}
	if err := <-errs; err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
		return err
	}
	return nil
}
