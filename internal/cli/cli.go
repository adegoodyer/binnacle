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

	"github.com/adegoodyer/binnacle/internal/beacons"
	"github.com/adegoodyer/binnacle/internal/bn"
	"github.com/adegoodyer/binnacle/internal/config"
	"github.com/adegoodyer/binnacle/internal/dashboard"
	"github.com/adegoodyer/binnacle/internal/homer"
	"github.com/adegoodyer/binnacle/internal/http"
	"github.com/adegoodyer/binnacle/internal/icons"
	"github.com/adegoodyer/binnacle/internal/live"
	"github.com/adegoodyer/binnacle/internal/pads"
	"github.com/adegoodyer/binnacle/internal/refs"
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
	root.SetFlagErrorFunc(sayFlagError)
	root.AddCommand(serveCmd(v), versionCmd(v), checkCmd(), iconsCmd(), importCmd(), searchCmd())
	return root
}

// NewSearch returns the root command for the binary called as bn: the search and nothing else, so that a search for
// "check" or "version" isn't taken for one of binnacle's commands.
func NewSearch(v version.Info) *cobra.Command {
	cmd := searchCmd()
	cmd.Use = "bn [words]"
	cmd.Version = v.String()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.SetHelpCommand(&cobra.Command{Hidden: true})
	cmd.SetFlagErrorFunc(sayFlagError)
	return cmd
}

// sayFlagError prints a mistake in the flags. Cobra is silenced because each command prints its own errors, but a bad flag
// stops it before the command runs.
func sayFlagError(cmd *cobra.Command, err error) error {
	fmt.Fprintf(cmd.ErrOrStderr(), "%s: %v - see %s --help\n", cmd.Root().Name(), err, cmd.CommandPath())
	return err
}

func searchCmd() *cobra.Command {
	var sections, web bool
	cmd := &cobra.Command{
		Use:   "search [words]",
		Short: "Search your links and notes in the terminal - the same as bn",
		Long: `Search the dashboard's links and your folders of notes, from this machine's own files. No server is needed.
~/.config/binnacle/cli.yaml says where they are.

  bn               the pages of your notes, and your links
  bn <words>       start with a search already typed (bn rollout undo)
  bn <page>        open a page straight away, when only one page's name has that word
  bn -a [words]    start on the tab with every section of every note
  bn --web         open the web app in your browser, at the address web: in cli.yaml gives

The words match exactly, in any order, and all must appear. Put ' before a word to match it loosely and ! before one to
leave out what has it. Start with # to search only notes, or @ to search only links.

  tab              the next matching line, and then the next result; shift-tab goes back
  enter            open the note in your editor at that line, or the link in your browser
  ctrl-c           copy the line without its comment, or the link's address
  ctrl-left/right  change tab and keep the search
  shift-up/down    scroll the preview
  esc              quit`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := os.UserHomeDir()
			if web && (len(args) > 0 || sections) {
				err = errors.New("--web opens the web app and takes no words or other options")
			}
			if err == nil {
				err = bn.Run(bn.Options{Words: args, Sections: sections, Web: web, Home: home, Machine: bn.ThisMachine(cmd.OutOrStdout()), Err: cmd.ErrOrStderr()})
			}
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "bn:", err)
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&sections, "all", "a", false, "start on the every section tab")
	cmd.Flags().BoolVarP(&web, "web", "w", false, "open the web app in your browser")
	return cmd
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

func importCmd() *cobra.Command {
	imp := &cobra.Command{
		Use:   "import",
		Short: "Make a binnacle config from another dashboard's",
	}
	imp.AddCommand(&cobra.Command{
		Use:   "homer <config.yml>",
		Short: "Write a binnacle config from a Homer config to stdout",
		Long: `Read a Homer config.yml and write the same dashboard as a binnacle config to stdout: Homer's groups as
groups, its items as single-link entries, its top links as a "Links" group, each item's tag and keywords as tags,
its subtitle as the description and a logo from the dashboard-icons set as the matching built-in icon.

What binnacle has no place for - the theme, colours, message, Font Awesome icons and logos from other sites - is
left out, and each thing left out is listed on stderr, so

  binnacle import homer config.yml > binnacle.yaml

keeps only the config in the file. The output is loaded as binnacle check would before it is written, so it
always passes.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fail := func(err error) error {
				fmt.Fprintln(cmd.ErrOrStderr(), "binnacle:", err)
				return err
			}
			src, err := os.ReadFile(args[0])
			if err != nil {
				return fail(err)
			}
			set, _, err := icons.Open(nil, "")
			if err != nil {
				return fail(err)
			}
			res, err := homer.Convert(src, set)
			if err != nil {
				return fail(fmt.Errorf("%s: %w", args[0], err))
			}
			// load what is about to be written, so a config check would refuse never leaves here
			tmp, err := os.CreateTemp("", "binnacle-import-*.yaml")
			if err != nil {
				return fail(err)
			}
			defer func() { _ = os.Remove(tmp.Name()) }()
			if _, err := tmp.Write(res.YAML); err != nil {
				return fail(err)
			}
			_ = tmp.Close()
			if _, probs := dashboard.Load(tmp.Name()); probs != nil {
				return fail(fmt.Errorf("the imported config doesn't load - please report this:\n%v", probs))
			}
			if _, err := cmd.OutOrStdout().Write(res.YAML); err != nil {
				return err
			}
			for _, n := range res.Notes {
				fmt.Fprintln(cmd.ErrOrStderr(), "note:", n)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "imported %d group(s) and %d entries, %d note(s)\n", res.Groups, res.Entries, len(res.Notes))
			return nil
		},
	})
	return imp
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
			notes := refs.New(dash, log)
			go notes.Run(ctx)
			opts := http.Options{Version: v, Log: log, Config: dash, Status: checks, Notes: notes, ServiceWorkerOff: cfg.ServiceWorkerOff}
			if cfg.DataDir != "" {
				if opts.Pads, err = pads.Open(cfg.DataDir); err == nil {
					opts.Beacons, err = beacons.Open(cfg.DataDir)
				}
				if err != nil {
					err = fmt.Errorf("BINNACLE_DATA_DIR: %w", err)
					log.Error("config", "error", err.Error())
					fmt.Fprintln(cmd.ErrOrStderr(), "binnacle:", err)
					return err
				}
				if !cfg.TitlesOff {
					opts.Titles = beacons.NewFetcher(v.Release)
				}
				go emptyTrash(ctx, "pads", opts.Pads.Empty, log)
				go emptyTrash(ctx, "beacons", opts.Beacons.Empty, log)
			}
			return serve(ctx, cfg.Listen, opts)
		},
	}
}

// emptyTrash removes what was deleted more than 30 days ago, now and once a day.
func emptyTrash(ctx context.Context, what string, empty func() (int, error), log *slog.Logger) {
	for {
		if n, err := empty(); err != nil {
			log.Error("emptying the trash", "of", what, "error", err.Error())
		} else if n > 0 {
			log.Info("emptied the trash", "of", what, "deleted", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

// newHTTPServer has a limit on every stage of a connection, so a slow or silent client can't hold one open.
func newHTTPServer(ctx context.Context, addr string, h nethttp.Handler) *nethttp.Server {
	return &nethttp.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
}

func serve(ctx context.Context, listen string, opts http.Options) error {
	log, v := opts.Log, opts.Version
	srv, err := http.New(opts)
	if err != nil {
		return err
	}
	hs := newHTTPServer(ctx, listen, srv.Handler())
	errs := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", listen, "release", v.Release, "commit", v.Commit)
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
