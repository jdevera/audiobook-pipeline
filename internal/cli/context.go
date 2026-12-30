package cli

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/api"
	"github.com/jdevera/audiobook-pipeline/internal/contexts"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type selected struct {
	service.Service
	target contexts.Context
}

func remoteService(c contexts.Context, actor string) service.Service {
	return api.NewNamedClient(c.Name, c.Server, actor)
}
func contextCommands(path string) *cobra.Command {
	root := &cobra.Command{Use: "context", Short: "Choose where commands run"}
	sub := func(use string, n int, change func(*cobra.Command, *contexts.Config, []string) error) *cobra.Command {
		return &cobra.Command{Use: use, Args: cobra.ExactArgs(n), RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := contexts.Load(path)
			if err != nil {
				return err
			}
			if err = change(cmd, &cfg, args); err != nil {
				return err
			}
			if cmd.Name() == "ls" {
				return nil
			}
			return cfg.Save(path)
		}}
	}
	root.AddCommand(sub("ls", 0, func(cmd *cobra.Command, c *contexts.Config, args []string) error {
		names := []string{"local"}
		for name := range c.Contexts {
			names = append(names, name)
		}
		sort.Strings(names)
		current, err := c.Pick("", "")
		if err != nil {
			return err
		}
		for _, name := range names {
			mark := " "
			if name == current.Name {
				mark = "*"
			}
			if _, err = fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", mark, name); err != nil {
				return err
			}
		}
		return nil
	}))
	add := &cobra.Command{Use: "add NAME URL", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := contexts.Load(path)
		if err != nil {
			return err
		}
		name := args[0]
		if name == "local" {
			return errors.New("local is reserved")
		}
		if _, ok := cfg.Contexts[name]; ok {
			return fmt.Errorf("context already exists: %s", name)
		}
		u, err := url.Parse(args[1])
		if err != nil || u.Host == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
			return errors.New("invalid server URL")
		}
		cfg.Contexts[name] = contexts.Context{Name: name, Server: args[1]}
		return cfg.Save(path)
	}}
	root.AddCommand(add)
	root.AddCommand(sub("use NAME", 1, func(cmd *cobra.Command, c *contexts.Config, args []string) error {
		if _, err := c.Pick(args[0], ""); err != nil {
			return err
		}
		c.Current = args[0]
		return nil
	}))
	root.AddCommand(sub("map NAME HERE THERE", 3, func(cmd *cobra.Command, c *contexts.Config, args []string) error {
		v, err := c.Pick(args[0], "")
		if err != nil {
			return err
		}
		if v.Name == "local" {
			return errors.New("local is reserved")
		}
		if !filepath.IsAbs(args[1]) || !filepath.IsAbs(args[2]) {
			return errors.New("use absolute paths")
		}
		m := contexts.Mapping{Here: filepath.Clean(args[1]), There: filepath.Clean(args[2])}
		for i, p := range v.Paths {
			if p.Here == m.Here {
				v.Paths[i] = m
				c.Contexts[v.Name] = v
				return nil
			}
		}
		v.Paths = append(v.Paths, m)
		c.Contexts[v.Name] = v
		return nil
	}))
	root.AddCommand(sub("rm NAME", 1, func(cmd *cobra.Command, c *contexts.Config, args []string) error {
		v, err := c.Pick(args[0], "")
		if err != nil {
			return err
		}
		if v.Name == "local" {
			return errors.New("local is reserved")
		}
		delete(c.Contexts, v.Name)
		if c.Current == v.Name {
			c.Current = "local"
			_, err = fmt.Fprintln(cmd.ErrOrStderr(), "current context is now local")
		}
		return err
	}))
	return root
}
func question(title, name string) string {
	where := ""
	if name != "" && name != "local" {
		where = " on " + name
	}
	return fmt.Sprintf("Cancel %q%s? [y/N]", title, where)
}
func missingPath(c contexts.Context, typed, mapped string) string {
	if typed != mapped {
		return fmt.Sprintf("%s does not exist on %s.", mapped, c.Name)
	}
	parts := strings.Split(strings.TrimPrefix(typed, "/"), "/")
	here := "/" + strings.Join(parts[:min(2, len(parts))], "/")
	there := "THERE"
	if strings.HasPrefix(here, "/Volumes/") {
		there = strings.Replace(here, "/Volumes/", "/mnt/", 1)
	}
	return fmt.Sprintf("%s does not exist on %s.\nNo path mapping applies. If this is a path on this Mac, add one with:\n  abp context map %s %s %s", typed, c.Name, c.Name, here, there)
}
