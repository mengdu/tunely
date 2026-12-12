package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Appearance struct {
	ShowTraySpeed bool    `yaml:"showTraySpeed,omitempty"`
	BorderWidth   float32 `yaml:"borderWidth,omitempty"`
	Theme         string  `yaml:"theme,omitempty"`
	Appearance    string  `yaml:"appearance,omitempty"` // "", "system", "light", "dark"
	Zoom          float32 `yaml:"zoom,omitempty"`
}

type Config struct {
	SchemaVersion int        `yaml:"schemaVersion"`
	Servers       []Server   `yaml:"servers"`
	Appearance    Appearance `yaml:"appearance"`
}

func Load(file string) (*Config, error) {
	conf := &Config{SchemaVersion: 1}
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		return conf, nil
	} else if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}

	if err := yaml.Unmarshal(data, conf); err != nil {
		return nil, fmt.Errorf("parse %s fail: %w", file, err)
	}

	if conf.SchemaVersion > 1 {
		return nil, fmt.Errorf("unsupported configuration version %d", conf.SchemaVersion)
	}
	seen := map[string]bool{}
	for i := range conf.Servers {
		s := &conf.Servers[i]
		if s.ID == "" {
			s.ID = NewID()
		}
		if seen[s.ID] {
			return nil, fmt.Errorf("duplicate server ID")
		}
		seen[s.ID] = true
		if err := s.Validate(); err != nil {
			return nil, fmt.Errorf("server %q: %w", s.Name, err)
		}
		for j := range s.Forwards {
			f := &s.Forwards[j]
			if f.ID == "" {
				f.ID = NewID()
			}
			if seen[f.ID] {
				return nil, fmt.Errorf("duplicate forward ID")
			}
			seen[f.ID] = true
			if err := f.Validate(); err != nil {
				return nil, fmt.Errorf("forward %q: %w", f.Name, err)
			}
		}
	}
	return conf, nil
}

func Save(file string, data *Config) error {
	buf, err := yaml.Marshal(data)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".config-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(buf); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
