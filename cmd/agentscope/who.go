package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-agentsync/agentscope/collect"
	"github.com/go-agentsync/agentscope/model"
	"github.com/go-agentsync/agentscope/who"
	"github.com/go-agentsync/agentscope/wire"
	"github.com/spf13/cobra"
)

// Exit statuses of `agentscope who`.
const (
	exitNotFound   = 3
	exitUnreadable = 2
)

// dialScope is replaced by a test: the real Dial is lazy and refuses almost
// nothing, so its error cannot be provoked on demand.
var dialScope = wire.Dial

// askServer puts the question to a running `agentscope serve`. A URL that cannot
// be dialled is an error like any other the server path gives: unreadable.
func askServer(ctx context.Context, url, q string) (who.Result, error) {
	cl, err := dialScope(url)
	if err != nil {
		return who.Result{}, errors.Join(who.ErrUnreadable, err)
	}
	defer cl.Close()
	return cl.Who(ctx, q)
}

// whoFor is the function the gRPC method Who calls: the same who.Ask the
// command runs locally, over the snapshot the hub holds.
func whoFor(claudeDir string) func(model.Snapshot, string) (who.Result, error) {
	return func(snap model.Snapshot, q string) (who.Result, error) {
		return who.Ask(snap, claudeDir, q, time.Now())
	}
}

func whoCmd() *cobra.Command {
	var (
		c      common
		asJSON bool
		server string
	)
	cmd := &cobra.Command{
		Use:   "who <owner/repo | session-id-prefix>",
		Short: "Who holds a lease, who is queued for it, and how to reach them",
		Long: `who answers, for an owner/repo, who holds its lease and who waits for it (in
first-come order), or, for the start of a session id, what that session holds
and awaits. Each session is shown with its note, active/idle state, number of
sub-agents and the name SendMessage reaches it by, "(unresolved)" when none
can be established.

The answer is computed by the same function the gRPC method Who calls. With
--server ws://127.0.0.1:8765/grpc the question is put to a running "agentscope
serve" instead of read locally.

Exit status: 0 answered; 3 nothing found (the stores were read and are empty
for the query); 2 unreadable (never printed as "nobody"); 1 any other error.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o, err := c.options()
			if err != nil {
				return err
			}
			var res who.Result
			if server != "" {
				res, err = askServer(cmd.Context(), server, args[0])
			} else {
				res, err = who.Ask(collect.New(o).Snapshot(), o.ClaudeDir, args[0], time.Now())
			}
			switch {
			case err == nil:
			case errors.Is(err, who.ErrNotFound):
				fmt.Fprintf(cmd.ErrOrStderr(), "nothing found for %q: no live lease and nobody in line (the stores were read)\n", args[0])
				return &exitError{exitNotFound, err}
			case errors.Is(err, who.ErrBadQuery):
				return err
			default:
				return &exitError{exitUnreadable, err}
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(res)
			}
			who.Render(cmd.OutOrStdout(), res)
			return nil
		},
	}
	c.bind(cmd)
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the answer as JSON")
	cmd.Flags().StringVar(&server, "server", "", "ask a running `agentscope serve` (ws://127.0.0.1:PORT/grpc) instead of reading locally")
	return cmd
}
