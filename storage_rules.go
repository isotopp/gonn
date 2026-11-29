package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"gonn/internal/groups"
)

const storageRulesFilename = "storage.yaml"

type storageRuleSettings struct {
	Name        string `yaml:"name"`
	Groups      string `yaml:"groups"`
	Destination string `yaml:"to"`
}

type storageRuleFile struct {
	Rules []storageRuleSettings `yaml:"rules"`
}

func readStorageRules(site string) ([]groups.StorageRule, error) {
	path := sitePath(site, storageRulesFilename)
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return compileStorageRules([]storageRuleSettings{{Name: "default", Groups: "*", Destination: "default"}})
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var cfg storageRuleFile
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s must contain one storage document", path)
	}
	rules, err := compileStorageRules(cfg.Rules)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return rules, nil
}

func compileStorageRules(settings []storageRuleSettings) ([]groups.StorageRule, error) {
	if len(settings) == 0 || strings.TrimSpace(settings[len(settings)-1].Groups) != "*" {
		return nil, errors.New("storage rules require a final catch-all")
	}
	seen := make(map[string]bool, len(settings))
	rules := make([]groups.StorageRule, 0, len(settings))
	for _, setting := range settings {
		if setting.Name == "" || seen[setting.Name] {
			return nil, fmt.Errorf("missing or duplicate storage rule name %q", setting.Name)
		}
		seen[setting.Name] = true
		if setting.Destination != "default" && setting.Destination != "trash" {
			return nil, fmt.Errorf("storage rule %q has unknown destination %q", setting.Name, setting.Destination)
		}
		policy, err := groups.Compile(setting.Groups)
		if err != nil {
			return nil, fmt.Errorf("storage rule %q: %w", setting.Name, err)
		}
		rules = append(rules, groups.StorageRule{Groups: policy, Destination: setting.Destination})
	}
	return rules, nil
}
