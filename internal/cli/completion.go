package cli

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/contexts"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func completeBooks(ctx context.Context, s service.Service, prefix string) []string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	items, err := s.List(ctx, false)
	if err != nil {
		return nil
	}
	var names []string
	for _, item := range items {
		if strings.HasPrefix(item.Book.ID, prefix) || strings.Contains(strings.ToLower(item.Book.TitleGuess), strings.ToLower(prefix)) {
			names = append(names, item.Book.ID+"\t"+item.Book.TitleGuess)
		}
	}
	return names
}
func completions(root *cobra.Command, s service.Service, path string) error {
	names := func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
		cfg, err := contexts.Load(path)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		items := []string{"local"}
		for name := range cfg.Contexts {
			items = append(items, name)
		}
		return items, cobra.ShellCompDirectiveNoFileComp
	}
	stages := func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
		return []string{"intake", "transform", "gather", "match", "chapters", "ready check", "embed", "import", "publish"}, cobra.ShellCompDirectiveNoFileComp
	}
	if err := root.RegisterFlagCompletionFunc("context", names); err != nil {
		return err
	}
	for _, cmd := range root.Commands() {
		switch cmd.Name() {
		case "context":
			for _, sub := range cmd.Commands() {
				if sub.Name() != "add" && sub.Name() != "ls" {
					sub.ValidArgsFunction = names
				}
			}
		case "checkout", "chapters", "set", "show", "review", "cancel", "approve", "pause", "resume", "run":
			cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
				if len(args) == 0 {
					cfg, err := contexts.Load(path)
					if err != nil {
						return nil, cobra.ShellCompDirectiveNoFileComp
					}
					flag, _ := cmd.Flags().GetString("context")
					target, err := cfg.Pick(flag, os.Getenv("ABP_CONTEXT"))
					if err != nil {
						return nil, cobra.ShellCompDirectiveNoFileComp
					}
					if target.Name != "local" {
						return completeBooks(cmd.Context(), remoteService(target, ""), prefix), cobra.ShellCompDirectiveNoFileComp
					}
					return completeBooks(cmd.Context(), s, prefix), cobra.ShellCompDirectiveNoFileComp
				}
				if cmd.Name() == "approve" && len(args) == 1 {
					return stages(cmd, args, prefix)
				}
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			if cmd.Name() == "pause" {
				if err := cmd.RegisterFlagCompletionFunc("after", stages); err != nil {
					return err
				}
			}
			if cmd.Name() == "run" {
				if err := cmd.RegisterFlagCompletionFunc("from", stages); err != nil {
					return err
				}
			}
		case "add", "serve":
			if err := cmd.RegisterFlagCompletionFunc("pause-after", stages); err != nil {
				return err
			}
		}
	}
	return nil
}
