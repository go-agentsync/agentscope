package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-agentsync/agentscope/burn"
	"github.com/go-agentsync/agentscope/collect"
	"github.com/spf13/cobra"
)

// parseSince reads a duration, with "d" for days ("7d" is 168h).
func parseSince(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.ParseFloat(days, 64)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("--since %q: want a positive duration such as 5h, 168h or 7d", s)
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("--since %q: want a positive duration such as 5h, 168h or 7d", s)
	}
	return d, nil
}

func burnCmd() *cobra.Command {
	var (
		claudeDir, cacheDir, since string
		top                        int
		asJSON, noCache            bool
	)
	cmd := &cobra.Command{
		Use:   "burn",
		Short: "Where the tokens went: per session and sub-agent, and the share the harness wastes",
		Long: `burn reads the transcripts under the Claude directory (read-only) and reports,
over --since, the tokens per session and per sub-agent by category (input, cache
write 5m/1h, cache read, output) and model, and six classes of harness-caused
waste with their turns and tokens: retries after a gate refusal (by gate), idle
wakes (a task notification answered without a tool call), the fixed cost of
starting a sub-agent, text injected by hooks (estimated, 4 bytes a token), and
turns run on a context above 150k and 250k.

It ends with a cache-miss section: the turns whose cache writes are at least half
of their prompt (and 5k tokens), by the gap since the previous turn of the same
transcript (under 5 min, 5-60 min, over 60 min) and by lifetime written (5m or
1h), and a verdict on whether the 1 hour lifetime pays: what the 5-60 minute gaps
would have cost as rewrites under the 5 minute lifetime against the premium of
1h writes over 5m ones (2x against 1.25x).

A streamed message is written on several lines; it is counted once, by
message.id. What was read is cached per transcript (size and modification time),
so a second run reads only what changed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := parseSince(since)
			if err != nil {
				return err
			}
			if top < 1 {
				return fmt.Errorf("--top must be at least 1")
			}
			if claudeDir == "" {
				def, err := collect.DefaultOptions()
				if err != nil {
					return err
				}
				claudeDir = def.ClaudeDir
			}
			cache := ""
			if !noCache {
				if cacheDir == "" {
					base, err := userCacheDir()
					if err != nil {
						return err
					}
					cacheDir = filepath.Join(base, "agentscope")
				}
				cache = filepath.Join(cacheDir, "burn.json")
			}
			now := time.Now()
			// Files are read from a margin before the window: a turn is kept or dropped
			// by its own date, but a file last written earlier cannot hold one.
			sums, st := burn.Load(filepath.Join(claudeDir, "projects"), cache, now.Add(-d))
			rep := burn.Build(sums, now.Add(-d), now, st)
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(struct {
					From, To  time.Time
					Total     burn.Tally
					ByModel   map[string]burn.Tally
					Consumers []burn.Consumer
					Classes   []burn.Class
					Agents    int
					Wakes     int
					Stats     burn.Stats
					CacheMiss burn.CacheMiss
				}{rep.From, rep.To, rep.Total, rep.ByModel, rep.Consumers[:min(top, len(rep.Consumers))], rep.Classes, rep.Agents, rep.Wakes, rep.Stats, rep.Miss})
			}
			burn.Render(cmd.OutOrStdout(), rep, top)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&since, "since", "5h", "window: a duration such as 5h or 168h, or days such as 7d")
	f.IntVar(&top, "top", 15, "consumers listed")
	f.StringVar(&claudeDir, "claude-dir", "", "the Claude Code data directory (read-only; default ~/.claude)")
	f.StringVar(&cacheDir, "cache-dir", "", "where the per-transcript summaries are kept (default <user cache dir>/agentscope)")
	f.BoolVar(&noCache, "no-cache", false, "read every transcript, keep nothing")
	f.BoolVar(&asJSON, "json", false, "print the report as JSON")
	return cmd
}
