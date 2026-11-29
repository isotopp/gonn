package main

import (
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"gonn/internal/groups"
)

const (
	storageRulesFilename = "storage.yaml"
	storageDraftFilename = "storage-proposed.yaml"
)

type storageRuleSettings struct {
	Name        string `yaml:"name"`
	Groups      string `yaml:"groups"`
	Destination string `yaml:"to"`
}

type storageBufferSettings struct {
	Name    string `yaml:"name"`
	Size    string `yaml:"size"`
	Retired bool   `yaml:"retired,omitempty"`
}

type storageConfiguration struct {
	Buffers []storageBufferSettings `yaml:"buffers"`
	Rules   []storageRuleSettings   `yaml:"rules"`
}

func defaultStorageConfiguration() storageConfiguration {
	return storageConfiguration{Rules: []storageRuleSettings{{Name: "default", Groups: "*", Destination: "default"}}}
}

func readStorageConfiguration(filename string) (storageConfiguration, error) {
	file, err := os.Open(filename)
	if err != nil {
		return storageConfiguration{}, err
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var cfg storageConfiguration
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", filename, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("%s must contain one storage document", filename)
	}
	return cfg, nil
}

func compileStorageRules(settings []storageRuleSettings, buffers map[string]bufferDefinition) ([]groups.StorageRule, error) {
	if len(settings) == 0 || strings.TrimSpace(settings[len(settings)-1].Groups) != "*" {
		return nil, errors.New("storage rules require a final catch-all")
	}
	seen := make(map[string]bool, len(settings))
	rules := make([]groups.StorageRule, 0, len(settings))
	for _, setting := range settings {
		if !validStorageName(setting.Name) || seen[setting.Name] {
			return nil, fmt.Errorf("invalid or duplicate storage rule name %q", setting.Name)
		}
		seen[setting.Name] = true
		if setting.Destination != "trash" {
			buffer, exists := buffers[setting.Destination]
			if !exists {
				return nil, fmt.Errorf("storage rule %q has unknown destination %q", setting.Name, setting.Destination)
			}
			if buffer.retired {
				return nil, fmt.Errorf("storage rule %q points to retired cycbuff %q", setting.Name, setting.Destination)
			}
		}
		policy, err := groups.Compile(setting.Groups)
		if err != nil {
			return nil, fmt.Errorf("storage rule %q: %w", setting.Name, err)
		}
		rules = append(rules, groups.StorageRule{Groups: policy, Destination: setting.Destination})
	}
	return rules, nil
}

type bufferDefinition struct {
	size    int64
	retired bool
}

func bufferDefinitions(settings []storageBufferSettings) (map[string]bufferDefinition, error) {
	definitions := make(map[string]bufferDefinition, len(settings))
	for _, entry := range settings {
		if !validStorageName(entry.Name) || entry.Name == "trash" {
			return nil, fmt.Errorf("invalid cycbuff name %q", entry.Name)
		}
		if _, exists := definitions[entry.Name]; exists {
			return nil, fmt.Errorf("duplicate cycbuff name %q", entry.Name)
		}
		capacity, err := parseBufferCapacity(entry.Size)
		if err != nil {
			return nil, fmt.Errorf("cycbuff %q: %w", entry.Name, err)
		}
		definitions[entry.Name] = bufferDefinition{size: capacity, retired: entry.Retired}
	}
	return definitions, nil
}

var storageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var capacityPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*(K|KB|KIB|M|MB|MIB|G|GB|GIB)$`)

func validStorageName(name string) bool { return storageName.MatchString(name) }

func parseBufferCapacity(input string) (int64, error) {
	parts := capacityPattern.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(input)))
	if parts == nil {
		return 0, fmt.Errorf("invalid capacity %q; use KiB, MiB, or GiB", input)
	}

	scale := int64(1 << 10)
	if parts[2][0] == 'M' {
		scale = 1 << 20
	} else if parts[2][0] == 'G' {
		scale = 1 << 30
	}

	value, _ := new(big.Rat).SetString(parts[1])
	value.Mul(value, big.NewRat(scale, 1))
	if value.Sign() <= 0 || !value.IsInt() || !value.Num().IsInt64() {
		return 0, fmt.Errorf("capacity %q must represent a whole number of bytes in range", input)
	}
	return value.Num().Int64(), nil
}

func formatBufferCapacity(bytes int64) string {
	for _, unit := range []struct {
		size int64
		name string
	}{{1 << 30, "GiB"}, {1 << 20, "MiB"}} {
		if bytes >= unit.size && bytes%unit.size == 0 {
			return fmt.Sprintf("%d %s", bytes/unit.size, unit.name)
		}
	}
	// The binary fraction of a KiB needs at most ten decimal digits.
	value := big.NewRat(bytes, 1<<10).FloatString(10)
	return strings.TrimRight(strings.TrimRight(value, "0"), ".") + " KiB"
}

func equalStorageConfigurations(a, b storageConfiguration) bool {
	return slices.Equal(a.Buffers, b.Buffers) && slices.Equal(a.Rules, b.Rules)
}
