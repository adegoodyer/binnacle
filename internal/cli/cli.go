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
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/binnacle/internal/config"
	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/http"
	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/status"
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
	root.AddCommand(serveCmd(v), versionCmd(v), checkCmd(), iconsCmd())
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

func checkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check [file]",
		Short: "Check a config and the files it includes - every problem, with its file and line",
		Long: `Check a config file - the one named, or BINNACLE_CONFIG - and every file it includes, against the
schema and the rules a schema can't express. Each problem is printed with its file and line; the exit code is 1
when there are any.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := os.Getenv("BINNACLE_CONFIG")
			if len(args) == 1 {
				path = args[0]
			}
			if path == "" {
				err := errors.New("name a config file, or set BINNACLE_CONFIG")
				fmt.Fprintln(cmd.ErrOrStderr(), "binnacle:", err)
				return err
			}
			d, probs := dashboard.Load(path)
			if probs != nil {
				for _, p := range probs {
					fmt.Fprintln(cmd.OutOrStdout(), p)
				}
				err := fmt.Errorf("%d problem(s) in %s", len(probs), path)
				fmt.Fprintln(cmd.ErrOrStderr(), "binnacle:", err)
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok: %d group(s), %d entries, from %d file(s)\n", len(d.Groups), len(d.Entries()), len(d.Files))
			return nil
		},
	}
}

func iconsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "icons [filter]",
		Short: "List the built-in icons - the names an entry's icon: can use",
		Long: `List the built-in icons, one name per line - only those containing filter, when given. An entry
whose name matches one gets it without icon:; "Argo CD" matches argo-cd.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			set, _, err := icons.Open(nil, "")
			if err != nil {
				return err
			}
			for _, n := range set.Builtin() {
				if len(args) == 0 || strings.Contains(n, strings.ToLower(args[0])) {
					fmt.Fprintln(cmd.OutOrStdout(), n)
				}
			}
			return nil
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
			// no dashboard to fall back on yet, so a config that doesn't load stops the start - with every problem
			dash, err := live.Open(cfg.Dashboard, log)
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "binnacle: BINNACLE_CONFIG doesn't load:")
				fmt.Fprintln(cmd.ErrOrStderr(), err)
				log.Error("config", "path", cfg.Dashboard, "error", "doesn't load - see binnacle check")
				return errors.New("BINNACLE_CONFIG doesn't load")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
			defer stop()
			go func() {
				if err := dash.Watch(ctx); err != nil {
					log.Error("config watch stopped - changes need a restart", "error", err.Error())
				}
			}()
			checks := status.New(dash, log, v.Release)
			go checks.Run(ctx)
			return serve(ctx, cfg, v, log, dash, checks)
		},
	}
}

func serve(ctx context.Context, cfg config.Config, v version.Info, log *slog.Logger, dash *live.Config, checks *status.Checker) error {
	srv, err := http.New(http.Options{Version: v, Log: log, Config: dash, Status: checks})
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
