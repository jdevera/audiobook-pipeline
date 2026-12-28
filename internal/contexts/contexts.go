package contexts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

type Mapping struct {
	Here  string `toml:"here"`
	There string `toml:"there"`
}
type Context struct {
	Name         string    `toml:"-"`
	Server       string    `toml:"server"`
	TokenFile    string    `toml:"token_file,omitempty"`
	TokenCommand []string  `toml:"token_command,omitempty"`
	Paths        []Mapping `toml:"paths,omitempty"`
}
type Config struct {
	Current  string             `toml:"current"`
	Contexts map[string]Context `toml:"contexts"`
}

func Load(path string) (Config, error) {
	c := Config{Contexts: map[string]Context{}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = toml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for name, v := range c.Contexts {
		v.Name = name
		c.Contexts[name] = v
	}
	return c, c.validate()
}
func (c Config) validate() error {
	if _, ok := c.Contexts["local"]; ok {
		return errors.New("local is reserved")
	}
	for name, v := range c.Contexts {
		if name == "" || v.Server == "" {
			return fmt.Errorf("invalid context %q", name)
		}
		if v.TokenFile != "" && len(v.TokenCommand) > 0 {
			return errors.New("choose one token source")
		}
	}
	return nil
}
func (c Config) Save(path string) error {
	if err := c.validate(); err != nil {
		return err
	}
	data, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.partial")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer func() { _ = os.Remove(tmp) }()
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func (c Config) Pick(flag, env string) (Context, error) {
	name := flag
	if name == "" {
		name = env
	}
	if name == "" {
		name = c.Current
	}
	if name == "" || name == "local" {
		return Context{Name: "local"}, nil
	}
	v, ok := c.Contexts[name]
	if !ok {
		return Context{}, fmt.Errorf("unknown context %q", name)
	}
	v.Name = name
	return v, nil
}
