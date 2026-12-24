package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/go-agentsync/agentscope/burn"
	"github.com/go-agentsync/agentscope/collect"
	"github.com/spf13/cobra"
)

func whatifCmd() *cobra.Command {
	var (
		claudeDir, since string
		workers          int
		asJSON           bool
	)
	cmd := &cobra.Command{
		Use:   "whatif",
		Short: "Replay past turns to price three savings before building them",
		Long: `whatif reads the transcripts under the Claude directory (read-only, no cache) and
replays the turns of --since under three changes: compressing tool output before
it enters the context, restarting long transcripts from a handoff, and rewriting
a refused pipeline that ends in head or tail instead of refusing it.

It runs no model, so every saving is an upper bound: the extra turns a model would
take for what it no longer sees are not in it. The compression section prints how
many extra turns cancel the saving. Weights are those of burn.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := parseSince(since)
			if err != nil {
				return err
			}
			if workers < 1 {
				return fmt.Errorf("--workers must be at least 1")
			}
			if claudeDir == "" {
				def, err := collect.DefaultOptions()
				if err != nil {
					return err
				}
				claudeDir = def.ClaudeDir
			}
			now := time.Now()
			traces, unreadable := burn.LoadTraces(filepath.Join(claudeDir, "projects"), now.Add(-d), workers)
			rep := burn.Replay(traces, unreadable, now.Add(-d), now)
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(rep)
			}
			burn.RenderWhatIf(cmd.OutOrStdout(), rep)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&since, "since", "7d", "window: a duration such as 5h or 168h, or days such as 7d")
	f.StringVar(&claudeDir, "claude-dir", "", "the Claude Code data directory (read-only; default ~/.claude)")
	f.IntVar(&workers, "workers", 4, "transcripts read at a time")
	f.BoolVar(&asJSON, "json", false, "print the replay as JSON")
	return cmd
}
