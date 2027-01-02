package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/sitefile"
)

const (
	rulesFilename = "storage.yaml"
	draftFilename = "storage-proposed.yaml"
)

// RuleSettings is one storage rule in storage.yaml: articles in the
// matching groups go to the named metabuf, or to trash.
type RuleSettings struct {
	Name        string `yaml:"name"`
	Groups      string `yaml:"groups"`
	Destination string `yaml:"to"`
}

// BufferSettings is one cycbuff in storage.yaml.
type BufferSettings struct {
	Name    string `yaml:"name"`
	Size    string `yaml:"size"`
	Retired bool   `yaml:"retired,omitempty"`
	// AutoRemove marks a retired cycbuff for removal once it is ready:
	// gonn removes it after the wrap sweep, expiry run, or drain that
	// clears its last reference.
	AutoRemove bool `yaml:"auto-remove,omitempty"`
}

// MetabufSettings names an ordered group of member cycbuffs. Rules
// write to metabufs, never to cycbuffs directly. Metabuf and cycbuff names
// are separate namespaces.
type MetabufSettings struct {
	Name    string   `yaml:"name"`
	Members []string `yaml:"members"`
}

// Configuration is the content of storage.yaml, or of the staged
// proposal storage-proposed.yaml.
type Configuration struct {
	Buffers  []BufferSettings  `yaml:"buffers"`
	Metabufs []MetabufSettings `yaml:"metabufs"`
	Rules    []RuleSettings    `yaml:"rules"`
}

// withImplicitMetabufs returns a copy of cfg in which every cycbuff that no
// metabuf lists joins the metabuf of the same name, created at the end of
// the list if needed. A configuration from before metabufs therefore loads
// with one single-member metabuf per cycbuff, and a newly added cycbuff gets
// its own metabuf. Saving the result writes the section out.
func withImplicitMetabufs(cfg Configuration) Configuration {
	next := cloneConfiguration(cfg)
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
		if index := MetabufIndex(next.Metabufs, buffer.Name); index >= 0 {
			next.Metabufs[index].Members = append(next.Metabufs[index].Members, buffer.Name)
			continue
		}
		next.Metabufs = append(next.Metabufs, MetabufSettings{Name: buffer.Name, Members: []string{buffer.Name}})
	}
	return next
}

func cloneConfiguration(cfg Configuration) Configuration {
	next := Configuration{
		Buffers: slices.Clone(cfg.Buffers),
		Rules:   slices.Clone(cfg.Rules),
	}
	for _, metabuf := range cfg.Metabufs {
		next.Metabufs = append(next.Metabufs, MetabufSettings{Name: metabuf.Name, Members: slices.Clone(metabuf.Members)})
	}
	return next
}

func MetabufIndex(settings []MetabufSettings, name string) int {
	return slices.IndexFunc(settings, func(metabuf MetabufSettings) bool { return metabuf.Name == name })
}

func defaultConfiguration() Configuration {
	return Configuration{Rules: []RuleSettings{{Name: "default", Groups: "*", Destination: "default"}}}
}

// ReadConfiguration reads one storage document from filename, refusing
// unknown keys. It returns an error wrapping fs.ErrNotExist when the file
// does not exist.
func ReadConfiguration(filename string) (Configuration, error) {
	file, err := os.Open(filename)
	if err != nil {
		return Configuration{}, err
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var cfg Configuration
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

func compile(cfg Configuration) (storageLayout, error) {
	buffers, err := bufferDefinitions(cfg.Buffers)
	if err != nil {
		return storageLayout{}, err
	}
	metabufs, err := metabufDefinitions(cfg.Metabufs, buffers)
	if err != nil {
		return storageLayout{}, err
	}
	rules, err := compileRules(cfg.Rules, buffers, metabufs)
	if err != nil {
		return storageLayout{}, err
	}
	return storageLayout{buffers: buffers, rules: rules}, nil
}

func metabufDefinitions(settings []MetabufSettings, buffers map[string]bufferDefinition) (map[string][]string, error) {
	metabufs := make(map[string][]string, len(settings))
	owners := make(map[string]string, len(buffers))
	for _, metabuf := range settings {
		if !validName(metabuf.Name) || metabuf.Name == "trash" {
			return nil, fmt.Errorf("invalid metabuf name %q", metabuf.Name)
		}
		if _, exists := metabufs[metabuf.Name]; exists {
			return nil, fmt.Errorf("duplicate metabuf name %q", metabuf.Name)
		}
		for _, member := range metabuf.Members {
			if _, exists := buffers[member]; !exists {
				return nil, fmt.Errorf("metabuf %q lists unknown buffer %q", metabuf.Name, member)
			}
			if owner, exists := owners[member]; exists {
				return nil, fmt.Errorf("buffer %q belongs to metabufs %q and %q", member, owner, metabuf.Name)
			}
			owners[member] = metabuf.Name
		}
		metabufs[metabuf.Name] = slices.Clone(metabuf.Members)
	}
	for name := range buffers {
		if _, exists := owners[name]; !exists {
			return nil, fmt.Errorf("buffer %q belongs to no metabuf", name)
		}
	}
	return metabufs, nil
}

func compileRules(settings []RuleSettings, buffers map[string]bufferDefinition, metabufs map[string][]string) ([]groups.StorageRule, error) {
	if len(settings) == 0 || strings.TrimSpace(settings[len(settings)-1].Groups) != "*" {
		return nil, errors.New("storage rules require a final catch-all")
	}
	seen := make(map[string]bool, len(settings))
	rules := make([]groups.StorageRule, 0, len(settings))
	for _, setting := range settings {
		if !validName(setting.Name) || seen[setting.Name] {
			return nil, fmt.Errorf("invalid or duplicate storage rule name %q", setting.Name)
		}
		seen[setting.Name] = true
		if setting.Destination != "trash" {
			members, exists := metabufs[setting.Destination]
			if !exists {
				if _, cycbuff := buffers[setting.Destination]; cycbuff {
					return nil, fmt.Errorf("storage rule %q names buffer %q; rules name a metabuf or trash", setting.Name, setting.Destination)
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

// RuleFor returns the rule by which an article is stored that is in the group and in
// no other. One with several groups goes by the first rule that takes any of them.
func (c Configuration) RuleFor(group string) (RuleSettings, bool) {
	for _, rule := range c.Rules {
		if policy, err := groups.Compile(rule.Groups); err == nil && policy.Match(group) {
			return rule, true
		}
	}
	return RuleSettings{}, false
}

type bufferDefinition struct {
	size    int64
	retired bool
}

func bufferDefinitions(settings []BufferSettings) (map[string]bufferDefinition, error) {
	definitions := make(map[string]bufferDefinition, len(settings))
	for _, entry := range settings {
		if !validName(entry.Name) || entry.Name == "trash" {
			return nil, fmt.Errorf("invalid buffer name %q", entry.Name)
		}
		if _, exists := definitions[entry.Name]; exists {
			return nil, fmt.Errorf("duplicate buffer name %q", entry.Name)
		}
		capacity, err := sitefile.ParseCapacity(entry.Size)
		if err != nil {
			return nil, fmt.Errorf("buffer %q: %w", entry.Name, err)
		}
		if entry.AutoRemove && !entry.Retired {
			return nil, fmt.Errorf("buffer %q is marked for automatic removal but not retired", entry.Name)
		}
		definitions[entry.Name] = bufferDefinition{size: capacity, retired: entry.Retired}
	}
	return definitions, nil
}

var storageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func validName(name string) bool { return storageName.MatchString(name) }

func equalConfigurations(a, b Configuration) bool {
	return slices.Equal(a.Buffers, b.Buffers) && equalMetabufs(a.Metabufs, b.Metabufs) && slices.Equal(a.Rules, b.Rules)
}

func equalMetabufs(a, b []MetabufSettings) bool {
	return slices.EqualFunc(a, b, func(x, y MetabufSettings) bool {
		return x.Name == y.Name && slices.Equal(x.Members, y.Members)
	})
}
