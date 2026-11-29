package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/go-agentsync/agentscope/budget"
	"github.com/go-agentsync/agentscope/clones"
	"github.com/go-agentsync/agentscope/collect"
	"github.com/go-agentsync/agentscope/guard"
	"github.com/go-agentsync/agentscope/queues"
	"github.com/go-agentsync/agentscope/quota"
	"github.com/go-agentsync/agentscope/serve"
	"github.com/go-agentsync/agentscope/tools"
	"github.com/go-agentsync/agentscope/usage"
	"github.com/go-agentsync/agentscope/webui"
	"github.com/go-agentsync/agentscope/wire"
	"github.com/spf13/cobra"
)

// budgetConfig is where the REST budget view reads: the default ledger and token
// file under the user's home. Tests replace it, so that none reads the real ones.
var budgetConfig = budget.Config{}

// toolsBin is the directory the tools view judges: ~/.local/bin. Tests replace it,
// so that none scans the real one or reaches the proxy or the checksum database.
var toolsBin = defaultToolsBin

func defaultToolsBin() string { return underHome(os.UserHomeDir, ".local", "bin") }

// clonesRoot is the workspace the clones view scans, and the way the user writes
// it. Tests replace it, so that none runs git over the real one.
var clonesRoot = defaultClonesRoot

const clonesDisplay = "~/Documents/VCS/GIT/localhost"

func defaultClonesRoot() string {
	return underHome(os.UserHomeDir, "Documents", "VCS", "GIT", "localhost")
}

// underHome is elems below the home directory, or a directory that does not exist
// when there is no home.
func underHome(home func() (string, error), elems ...string) string {
	h, err := home()
	if err != nil {
		return filepath.Join(os.TempDir(), "agentscope-no-home")
	}
	return filepath.Join(append([]string{h}, elems...)...)
}

// quotaRunner reads the official usage and recurRunner the lessons' recurrences;
// tests replace them.
var (
	quotaRunner quota.Runner = quota.Exec
	recurRunner guard.Runner = guard.Exec
)

func serveCmd() *cobra.Command {
	var (
		c        common
		addr     string
		web      string
		cacheDir string
		history  string
		interval time.Duration
		showOrg  bool
		memDir   string
	)
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the live view on 127.0.0.1",
		Long: `serve collects the network every --interval and serves the browser UI and a
gRPC stream of snapshots (over a WebSocket, so the wasm UI speaks the same
gRPC a terminal client would) on a loopback address.

The address must be a loopback IP; every request must carry a Host header naming
it (DNS-rebinding defence); the only methods are GET and HEAD.

The browser UI (wasm) is built on first run from the sources that belong to this
binary, with the local Go toolchain, into the user cache directory, once per
version and toolchain. --web DIR serves a directory you built instead and needs
no Go toolchain.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			o, err := c.options()
			if err != nil {
				return err
			}
			if interval < 500*time.Millisecond {
				return fmt.Errorf("--interval must be at least 500ms")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			dir := web
			if dir == "" {
				if dir, err = webui.Ensure(ctx, webui.Options{CacheDir: cacheDir, Out: cmd.OutOrStdout()}); err != nil {
					return err
				}
			}
			if dir, err = absPath(dir); err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
				return fmt.Errorf("no UI in %s: %w", dir, err)
			}
			ui, source := os.DirFS(dir), "the UI in "+dir
			ucache, uconf, err := usageDirs(cacheDir, history)
			if err != nil {
				return err
			}
			eng := usage.NewEngine(o.ClaudeDir, ucache, uconf, quotaRunner)
			if showOrg {
				eng.ShowOrg(o.ClaudeDir)
			}
			eng.SetRecur(&guard.Source{Dir: guard.MemoryDir(memDir, o.ClaudeDir), Run: recurRunner})
			budgets := &budget.Runner{Eng: budget.New(budgetConfig)}
			toolRun := &tools.Runner{Eng: tools.New(toolsBin(), "~/.local/bin", filepath.Join(ucache, "tools"))}
			cloneRun := &clones.Runner{Eng: clones.New(clonesRoot(), clonesDisplay)}
			inner := clones.Source{Inner: tools.Source{Inner: budget.Source{Inner: usage.Source{Inner: collect.New(o), Eng: eng}, Run: budgets}, Run: toolRun}, Run: cloneRun}
			hub := wire.NewHub(queues.Source{Inner: inner, Cfg: queues.Config{ClaudeDir: o.ClaudeDir}}, interval, 10*time.Second)
			hub.SetRenamer(eng)
			hub.SetColorer(eng)
			hub.SetPrefser(eng)
			hub.SetWho(whoFor(o.ClaudeDir))
			srv, err := serve.New(serve.Config{Addr: addr, Web: ui, Scope: hub})
			if err != nil {
				return err
			}
			go hub.Run(ctx)
			go eng.Run(ctx)
			go budgets.Run(ctx)
			go toolRun.Run(ctx)
			go cloneRun.Run(ctx)
			fmt.Fprintf(cmd.OutOrStdout(), "agentscope %s serving %s (%s); Ctrl-C to stop\n", version(), srv.URL(), source)
			return srv.Serve(ctx)
		},
	}
	c.bind(cmd)
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:8765", "loopback address to listen on (port 0 picks one)")
	cmd.Flags().StringVar(&web, "web", "", "serve the UI from this directory instead of building it on first run")
	cmd.Flags().StringVar(&cacheDir, "cache-dir", "", "where the built UI is kept (default <user cache dir>/agentscope)")
	cmd.Flags().StringVar(&history, "history-dir", "", "where the official usage readings are recorded (default <user config dir>/agentscope)")
	cmd.Flags().BoolVar(&showOrg, "show-org", false, "offer the organisation's name (from ~/.claude.json) as the suggested value of the Rename dialog; off, no organisation name is read or sent")
	cmd.Flags().StringVar(&memDir, "memory-dir", "", "the memory directory `recur --json` reads for the Guardrails tab (default: the one under the Claude directory whose recur ledger was written last)")
	cmd.Flags().DurationVar(&interval, "interval", 2*time.Second, "how often the network is collected")
	return cmd
}

// userCacheDir, userConfigDir and absPath are replaced by a test that needs them
// to fail.
var (
	absPath       = filepath.Abs
	userCacheDir  = os.UserCacheDir
	userConfigDir = os.UserConfigDir
)

// usageDirs are where the Quota tab keeps what it learns: the transcript sums in
// the cache directory (rebuildable), the recorded official readings in the
// config directory (not rebuildable, so not a cache).
func usageDirs(cacheDir, history string) (cache, config string, err error) {
	if cacheDir == "" {
		base, err := userCacheDir()
		if err != nil {
			return "", "", err
		}
		cacheDir = filepath.Join(base, "agentscope")
	}
	if history == "" {
		base, err := userConfigDir()
		if err != nil {
			return "", "", err
		}
		history = filepath.Join(base, "agentscope")
	}
	return cacheDir, history, nil
}
