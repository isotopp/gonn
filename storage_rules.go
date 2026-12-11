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
	// AutoRemove marks a retired cycbuff for removal once it is ready:
	// gonn removes it after the wrap sweep, expiry run, or drain that
	// clears its last reference.
	AutoRemove bool `yaml:"auto-remove,omitempty"`
}

// storageMetabufSettings names an ordered group of member cycbuffs. Rules
// write to metabufs, never to cycbuffs directly. Metabuf and cycbuff names
// are separate namespaces.
type storageMetabufSettings struct {
	Name    string   `yaml:"name"`
	Members []string `yaml:"members"`
}

type storageConfiguration struct {
	Buffers  []storageBufferSettings  `yaml:"buffers"`
	Metabufs []storageMetabufSettings `yaml:"metabufs"`
	Rules    []storageRuleSettings    `yaml:"rules"`
}

// withImplicitMetabufs returns a copy of cfg in which every cycbuff that no
// metabuf lists joins the metabuf of the same name, created at the end of
// the list if needed. A configuration from before metabufs therefore loads
// with one single-member metabuf per cycbuff, and a newly added cycbuff gets
// its own metabuf. Saving the result writes the section out.
func withImplicitMetabufs(cfg storageConfiguration) storageConfiguration {
	next := cloneStorageConfiguration(cfg)
	listed := make(map[string]bool)
	for _, metabuf := range next.Metabufs {
		for _, member := range metabuf.Members {
			listed[member] = true
		}
	}
	for _, buffer := range next.Buffers {
		if listed[buffer.Name] {
			continue
		}
		listed[buffer.Name] = true
		if index := metabufIndex(next.Metabufs, buffer.Name); index >= 0 {
			next.Metabufs[index].Members = append(next.Metabufs[index].Members, buffer.Name)
			continue
		}
		next.Metabufs = append(next.Metabufs, storageMetabufSettings{Name: buffer.Name, Members: []string{buffer.Name}})
	}
	return next
}

func cloneStorageConfiguration(cfg storageConfiguration) storageConfiguration {
	next := storageConfiguration{
		Buffers: slices.Clone(cfg.Buffers),
		Rules:   slices.Clone(cfg.Rules),
	}
	for _, metabuf := range cfg.Metabufs {
		next.Metabufs = append(next.Metabufs, storageMetabufSettings{Name: metabuf.Name, Members: slices.Clone(metabuf.Members)})
	}
	return next
}

func metabufIndex(settings []storageMetabufSettings, name string) int {
	return slices.IndexFunc(settings, func(metabuf storageMetabufSettings) bool { return metabuf.Name == name })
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

// storageLayout is a validated storage configuration: its cycbuffs and the
// compiled rules. The metabufs are validated too; the running storage reads
// their members from the configuration.
type storageLayout struct {
	buffers map[string]bufferDefinition
	rules   []groups.StorageRule
}

func compileStorage(cfg storageConfiguration) (storageLayout, error) {
	buffers, err := bufferDefinitions(cfg.Buffers)
	if err != nil {
		return storageLayout{}, err
	}
	metabufs, err := metabufDefinitions(cfg.Metabufs, buffers)
	if err != nil {
		return storageLayout{}, err
	}
	rules, err := compileStorageRules(cfg.Rules, buffers, metabufs)
	if err != nil {
		return storageLayout{}, err
	}
	return storageLayout{buffers: buffers, rules: rules}, nil
}

func metabufDefinitions(settings []storageMetabufSettings, buffers map[string]bufferDefinition) (map[string][]string, error) {
	metabufs := make(map[string][]string, len(settings))
	owners := make(map[string]string, len(buffers))
	for _, metabuf := range settings {
		if !validStorageName(metabuf.Name) || metabuf.Name == "trash" {
			return nil, fmt.Errorf("invalid metabuf name %q", metabuf.Name)
		}
		if _, exists := metabufs[metabuf.Name]; exists {
			return nil, fmt.Errorf("duplicate metabuf name %q", metabuf.Name)
		}
		for _, member := range metabuf.Members {
			if _, exists := buffers[member]; !exists {
				return nil, fmt.Errorf("metabuf %q lists unknown cycbuff %q", metabuf.Name, member)
			}
			if owner, exists := owners[member]; exists {
				return nil, fmt.Errorf("cycbuff %q belongs to metabufs %q and %q", member, owner, metabuf.Name)
			}
			owners[member] = metabuf.Name
		}
		metabufs[metabuf.Name] = slices.Clone(metabuf.Members)
	}
	for name := range buffers {
		if _, exists := owners[name]; !exists {
			return nil, fmt.Errorf("cycbuff %q belongs to no metabuf", name)
		}
	}
	return metabufs, nil
}

func compileStorageRules(settings []storageRuleSettings, buffers map[string]bufferDefinition, metabufs map[string][]string) ([]groups.StorageRule, error) {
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
			members, exists := metabufs[setting.Destination]
			if !exists {
				if _, cycbuff := buffers[setting.Destination]; cycbuff {
					return nil, fmt.Errorf("storage rule %q names cycbuff %q; rules name a metabuf or trash", setting.Name, setting.Destination)
				}
				return nil, fmt.Errorf("storage rule %q has unknown metabuf %q", setting.Name, setting.Destination)
			}
			if !slices.ContainsFunc(members, func(member string) bool { return !buffers[member].retired }) {
				return nil, fmt.Errorf("storage rule %q points to metabuf %q, which has no active member", setting.Name, setting.Destination)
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
		if entry.AutoRemove && !entry.Retired {
			return nil, fmt.Errorf("cycbuff %q is marked for automatic removal but not retired", entry.Name)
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
	return slices.Equal(a.Buffers, b.Buffers) && equalMetabufs(a.Metabufs, b.Metabufs) && slices.Equal(a.Rules, b.Rules)
}

func equalMetabufs(a, b []storageMetabufSettings) bool {
	return slices.EqualFunc(a, b, func(x, y storageMetabufSettings) bool {
		return x.Name == y.Name && slices.Equal(x.Members, y.Members)
	})
}
