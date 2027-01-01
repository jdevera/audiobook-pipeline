package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/abs"
	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/authors"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/contexts"
	"github.com/jdevera/audiobook-pipeline/internal/embed"
	"github.com/jdevera/audiobook-pipeline/internal/gather"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/library"
	"github.com/jdevera/audiobook-pipeline/internal/marks"
	"github.com/jdevera/audiobook-pipeline/internal/match"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/plex"
	"github.com/jdevera/audiobook-pipeline/internal/publish"
	"github.com/jdevera/audiobook-pipeline/internal/ready"
	"github.com/jdevera/audiobook-pipeline/internal/servers"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/speech"
	"github.com/jdevera/audiobook-pipeline/internal/store"
	"github.com/jdevera/audiobook-pipeline/internal/tags"
	"github.com/jdevera/audiobook-pipeline/internal/transform"
)

func commands(s service.Service, r *pipeline.Runner, source *intake.Stage) *cobra.Command {
	root := &cobra.Command{Use: "abp", Short: "Prepare audiobooks", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(checkCommand(s), libraryList(s), author(s), coverCommand(), chaptersCmd(s), setField(s), add(s), list(s), show(s), work(s, r), serve(r, source))
	root.AddCommand(controls(s)...)
	root.AddCommand(reviewCommand(s, r))
	root.AddCommand(statusCommand(s))
	root.AddCommand(checkout(s)...)
	return root
}
func setting(key, fallback string) string {
	if value := os.Getenv("ABP_" + key); value != "" {
		return value
	}
	return fallback
}
func Execute() {
	if err := execute(); err != nil {
		if errors.Is(err, errDifferences) {
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, errBanner) {
			os.Exit(10)
		}
		os.Exit(1)
	}
}
func execute() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	r := &pipeline.Runner{}
	s := &selected{Service: service.NewLocal(r, "")}
	source := &intake.Stage{}
	root := commands(s, r, source)
	flags := root.PersistentFlags()
	var models string
	flags.StringVar(&models, "models", setting("MODELS", ""), "model folder (default models beside the database)")
	var program string
	flags.StringVar(&program, "speech", setting("SPEECH", "parakeet-cli"), "speech program or off")
	override := os.Getenv("ABP_SPEECH_MODEL")
	var model speech.Model
	var unfinished string
	flags.StringVar(&unfinished, "unfinished", setting("UNFINISHED", ""), "additional unfinished file endings, separated by commas")
	flags.StringVar(&r.Hooks.Dir, "hooks", setting("HOOKS", ""), "folder containing stage hooks")
	configPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "abp", "config.toml")
	if os.Getenv("XDG_CONFIG_HOME") == "" {
		configPath = filepath.Join(home, ".config", "abp", "config.toml")
	}
	var flag string
	flags.StringVar(&flag, "context", "", "where commands run")
	root.AddCommand(contextCommands(configPath))
	if err := completions(root, s, configPath); err != nil {
		return err
	}
	flags.StringVar(&r.Root, "root", setting("ROOT", filepath.Join(home, ".local/state/abp")), "pipeline folder")
	var db string
	stores, set := os.LookupEnv("ABP_STORES")
	if !set {
		stores = "us,uk,es"
	}
	flags.StringVar(&stores, "stores", stores, "Audible stores in order. Empty stops after Transform")
	modelCommands := &cobra.Command{Use: "models", Short: "Manage speech and chapter models"}
	modelCommands.AddCommand(modelCheck())
	modelCommands.AddCommand(&cobra.Command{Use: "download", Short: "Download the speech model for offline use", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		if stores == "" {
			return errors.New("ABP_STORES is empty, so speech recognition is disabled")
		}
		if program == "off" {
			return errors.New("listening is off")
		}
		path, err := model.Resolve(cmd.Context(), override, nil)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
		return err
	}})
	root.AddCommand(modelCommands)
	var auto string
	flags.StringVar(&auto, "auto-approve", setting("AUTO_APPROVE", ""), "stages to accept automatically when there are no doubts")
	flags.StringVar(&db, "db", setting("DB", ""), "SQLite path (default ROOT/abp.db)")
	flags.StringVar(&r.Actor, "actor", setting("ACTOR", os.Getenv("USER")), "name for the log")
	var tools media.Tools
	flags.StringVar(&tools.FFmpeg, "ffmpeg", setting("FFMPEG", "ffmpeg"), "ffmpeg program")
	flags.StringVar(&tools.FFprobe, "ffprobe", setting("FFPROBE", "ffprobe"), "ffprobe program")
	limits := transform.DefaultLimits()
	for _, opt := range []struct {
		name, key string
		value     *int
	}{{"mono-min", "MONO_MIN", &limits.MonoMin}, {"mono-max", "MONO_MAX", &limits.MonoMax}, {"stereo-min", "STEREO_MIN", &limits.StereoMin}, {"stereo-max", "STEREO_MAX", &limits.StereoMax}} {
		v, err := strconv.Atoi(setting(opt.key, strconv.Itoa(*opt.value)))
		if err != nil {
			return err
		}
		flags.IntVar(opt.value, opt.name, v, "bitrate in kbit/s")
	}
	share, err := strconv.ParseFloat(setting("MONO_SHARE", "0.90"), 64)
	if err != nil {
		return err
	}
	flags.Float64Var(&limits.MonoShare, "mono-share", share, "minimum fraction of mono audio")
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Parent() != nil && (cmd.Parent().Name() == "context" || cmd.Parent().Name() == "cover") || cmd.Name() == "completion" {
			return nil
		}
		source.Unfinished, err = intake.ParseUnfinished(unfinished)
		if err != nil {
			return err
		}
		cfg, err := contexts.Load(configPath)
		if err != nil {
			return err
		}
		env := os.Getenv("ABP_CONTEXT")
		target, err := cfg.Pick(flag, env)
		if err != nil {
			return err
		}
		s.target = target
		if target.Name != "local" && cmd.Parent() != modelCommands {
			if cmd.Name() == "serve" || cmd.Name() == "work" {
				if flag != "" || env != "" {
					return errors.New("serve and work require local")
				}
				if _, err = fmt.Fprintln(cmd.ErrOrStderr(), "running here in local"); err != nil {
					return err
				}
			} else {
				s.Service = remoteService(target, r.Actor)
				return nil
			}
		}
		source.Credentials, err = loadCredentials()
		if err != nil {
			return err
		}
		if limits.MonoMin <= 0 || limits.StereoMin <= 0 || limits.MonoMax < limits.MonoMin || limits.StereoMax < limits.StereoMin || !(limits.MonoShare >= 0 && limits.MonoShare <= 1) {
			return errors.New("invalid bitrate limits")
		}
		r.Root, err = filepath.Abs(r.Root)
		if err != nil {
			return err
		}
		if db == "" {
			db = filepath.Join(r.Root, "abp.db")
		}
		if models == "" {
			models = filepath.Join(filepath.Dir(db), "models")
		}
		model = speech.DefaultModel(models)
		if cmd.Parent() == modelCommands {
			return nil
		}
		if err = os.MkdirAll(r.Root, 0777); err != nil {
			return err
		} // #nosec G301 -- Shared folders use the umask.
		if err = os.MkdirAll(filepath.Dir(db), 0700); err != nil {
			return err
		}
		r.Store, err = store.Open(db)
		if err != nil {
			return err
		}
		source.Tools = tools
		r.Stages = []pipeline.Stage{source, &transform.Stage{Tools: tools, Limits: limits}}
		if stores != "" {
			names := strings.Split(stores, ",")
			for i, name := range names {
				names[i] = strings.TrimSpace(name)
				if !audible.ValidStore(names[i]) {
					return fmt.Errorf("unknown store %q", name)
				}
			}
			var autoMatch, autoChapters bool
			for _, name := range strings.Split(auto, ",") {
				if strings.TrimSpace(name) == "chapters" {
					autoChapters = true
				}
				if strings.TrimSpace(name) == "match" {
					autoMatch = true
				}
			}
			tuning := chapters.DefaultSettings()
			tuning.ClipSeconds, err = strconv.ParseFloat(setting("CHAPTER_CLIP_SECONDS", strconv.FormatFloat(tuning.ClipSeconds, 'f', -1, 64)), 64)
			if err != nil {
				return err
			}
			tuning.TitlePauseSeconds, err = strconv.ParseFloat(setting("CHAPTER_TITLE_PAUSE_SECONDS", strconv.FormatFloat(tuning.TitlePauseSeconds, 'f', -1, 64)), 64)
			if err != nil {
				return err
			}
			if err = tuning.Validate(); err != nil {
				return err
			}
			chapterStage := chapters.Stage{Tools: tools, AutoApprove: autoChapters, Settings: tuning}
			chapterStage.Advisor = chapterAdvisor()
			if program != "off" {
				chapterStage.Open = func(ctx context.Context, note, progress func(string)) (speech.Listener, error) {
					m := model
					m.Progress = progress
					return m.Open(ctx, program, override, tools, note)
				}
			}
			r.Stages = append(r.Stages, gather.Stage{Stores: names, Client: catalogClient()}, match.Stage{AutoApprove: autoMatch}, chapterStage, ready.Stage{Store: r.Store, Tools: tools}, embed.Stage{Tools: tools, Tags: tags.Writer{Program: setting("ATOMICPARSLEY", "AtomicParsley")}, Marks: marks.Writer{Program: setting("MP4CHAPS", "mp4chaps")}, Library: setting("LIBRARY", "")})
			if root := setting("LIBRARY", ""); root != "" {
				r.Stages = append(r.Stages, library.Stage{
					Store: r.Store, Root: root, Authors: &authors.Manager{Store: r.Store, Client: catalogClient(), Credentials: source.Credentials},
				})
				wait, err := time.ParseDuration(setting("PUBLISH_WAIT", "5m"))
				if err != nil || wait <= 0 {
					return errors.New("invalid publish wait")
				}
				clients := serverClients(root)
				r.Stages = append(r.Stages, publish.Stage{Store: r.Store, Servers: clients, Wait: wait})
			}
		}
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err = root.ExecuteContext(ctx)
	if r.Store != nil {
		return errors.Join(err, r.Store.Close())
	}
	return err
}
func catalogClient() *audible.Client {
	c := &audible.Client{Audnexus: os.Getenv("ABP_AUDNEXUS_URL")}
	if base := os.Getenv("ABP_AUDIBLE_URL"); base != "" {
		c.Base = func(store string) string { return strings.ReplaceAll(base, "{store}", store) }
	}
	return c
}

func serverClients(root string) []servers.Server {
	var out []servers.Server
	config := func(key string) servers.Config {
		return servers.Config{Root: root, URL: setting(key+"_URL", ""), Path: setting(key+"_PATH", ""), Library: setting(key+"_LIBRARY", "Audiobooks"), TokenFile: setting(key+"_TOKEN_FILE", "")}
	}
	if c := config("PLEX"); c.URL != "" {
		out = append(out, plex.Client{Config: c})
	}
	if c := config("ABS"); c.URL != "" {
		out = append(out, abs.Client{Config: c})
	}
	return out
}
