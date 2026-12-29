package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func statusCommand(s service.Service) *cobra.Command {
	var asJSON, log bool
	cmd := &cobra.Command{Use: "status", Short: "See what is running and what needs you", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		v, err := service.Overview(cmd.Context(), s)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if selected, ok := s.(*selected); ok && selected.target.Name != "" {
			v.Context = selected.target.Name
			if v.Context != "local" {
				for _, rows := range [][]service.StatusItem{v.NeedsYou, v.Stopped} {
					for i := range rows {
						if rows[i].Next == "abp work" {
							rows[i].Next = "Start the worker on " + v.Context
						} else if strings.HasPrefix(rows[i].Next, "abp ") {
							rows[i].Next = "abp --context " + v.Context + " " + strings.TrimPrefix(rows[i].Next, "abp ")
						}
					}
				}
			}
		}
		if asJSON {
			return json.NewEncoder(out).Encode(v)
		}
		style := terminalDisplay(out)
		worker := "Worker stopped"
		if v.Worker {
			worker = "Worker running"
		}
		if v.Context != "" {
			worker = v.Context + " · " + worker
		}
		if _, err = fmt.Fprintf(out, "%s · %d automatic · %d waiting for you · %d stopped\n", worker, len(v.Automatic), len(v.NeedsYou), len(v.Stopped)); err != nil {
			return err
		}
		for _, group := range []struct {
			heading string
			items   []service.StatusItem
		}{
			{style.warning("Needs your decision"), v.NeedsYou},
			{style.heading("Automatic"), v.Automatic},
			{style.heading("Stopped"), v.Stopped},
			{style.heading("Completed"), v.Completed},
		} {
			if len(group.items) == 0 {
				continue
			}
			if _, err = fmt.Fprintln(out, "\n"+group.heading); err != nil {
				return err
			}
			for _, row := range group.items {
				if err = style.bookRow(out, row, log); err != nil {
					return err
				}
				if row.Next != "" {
					if _, err = fmt.Fprintln(out, "  "+style.key(row.Next)); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print worker and book states as JSON")
	cmd.Flags().BoolVar(&log, "log", false, "show the last log entry for each book")
	return cmd
}
