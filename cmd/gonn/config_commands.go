package main

import (
	"fmt"
	"log/slog"
	"strings"
	"text/tabwriter"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"

	"github.com/spf13/cobra"
)

func configCommand(site *string) *cobra.Command {
	config := &cobra.Command{Use: "config", Short: "Manage the running site's configuration"}
	var sources bool
	show := withJSONOutput(&cobra.Command{
		Use:   "show",
		Short: "Show the running site's active settings as YAML",
		Long: "Show the running site's active settings as YAML: site.yaml with the serve\n" +
			"flags and variables over it.\n\n" +
			"With --sources, list every setting of the table instead, one per line, with\n" +
			"its value in use and where it came from: flag, env, site.yaml or default.\n" +
			"With --output json, which needs --sources, each setting also has its kind,\n" +
			"default and description, and how a change of it takes effect.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if sources {
				return runStructuredCommand[settingsReply](cmd, *site, control.Request{Action: "config.sources"})
			}
			if selectedOutput(cmd) == outputJSON {
				return usageErrorf("gonn config show prints JSON only with --sources")
			}
			return runControlCommand(cmd, *site, control.Request{Action: "config.show"})
		},
	})
	show.Flags().BoolVar(&sources, "sources", false, "list each setting's value in use and its source")
	config.AddCommand(
		show,
		&cobra.Command{
			Use:     "set <setting> <value>",
			Short:   "Validate, save, and activate a site setting",
			Long:    configSetLong(),
			Example: "  gonn config set nntp.implicit-tls 127.0.0.1:2563",
			Args:    cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, control.Request{Action: "config.set", Args: args})
			},
		},
	)
	return config
}

func (s *daemon) showConfig() (string, error) {
	data, err := sitefile.MarshalYAML(s.cfg)
	return string(data), err
}

// sources requires the daemon's mutex. It is every setting of the table
// in use, with its source: the site configuration as last activated, and
// the runtime settings as at start.
func (s *daemon) sources() []site.Origin {
	return append(site.SiteSources(s.cfg, s.keys, s.flags, s.env), s.runtimeSources...)
}

// settingsReply is the reply of config show --sources: each setting of the table.
type settingsReply struct {
	Settings []site.State `json:"settings"`
	// Paths has the keys below paths, which only site.yaml sets.
	Paths []site.State `json:"paths"`
	// SiteYAMLError is why gonn cannot read site.yaml as it is now, so that a reload
	// would fail and nobody knows what waits there.
	SiteYAMLError string `json:"site_yaml_error,omitempty"`
}

// Text lists each setting, its value in use, "" when empty, and its source, in
// aligned columns.
func (r settingsReply) Text() string {
	var out strings.Builder
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SETTING\tVALUE\tSOURCE")
	for _, setting := range r.Settings {
		value := setting.Value
		if value == "" {
			value = `""`
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", setting.Key, value, setting.Source)
	}
	_ = w.Flush()
	return out.String()
}

// settings lists the settings in use, with what waits in site.yaml.
func (s *daemon) settings() settingsReply {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, keys, err := site.ReadKeys(s.site)
	var waiting map[string]string
	if err == nil {
		waiting, err = site.Waiting(s.cfg, file, keys, s.flags, s.env)
	}
	reply := settingsReply{Settings: site.States(s.sources(), s.flags, s.env, waiting)}
	if err != nil {
		reply.Paths = site.PathStates(s.cfg, nil)
		reply.SiteYAMLError = err.Error()
	} else {
		reply.Paths = site.PathStates(s.cfg, &file)
	}
	return reply
}

// logSources logs the source of every setting, by its key, in the
// settings-sources line: at start and after each reload. The values are in
// the runtime-settings line and in config show.
func logSources(siteSources, runtimeSources []site.Origin) {
	slog.Info("settings sources", site.SourcesLogArgs(append(siteSources, runtimeSources...))...)
}

// configSetLong is the help of config set: the keys that reload applies,
// by section, from the settings table.
func configSetLong() string {
	var help strings.Builder
	help.WriteString("Set one of these site.yaml keys, which take effect at once (a section and key\n" +
		"are written section.key, such as articles.max-bytes):\n\n")
	for _, section := range site.SettableSections() {
		help.WriteString("  ")
		if section.Name != "" {
			help.WriteString(section.Name + ": ")
		}
		help.WriteString(strings.Join(section.Keys, ", ") + "\n")
	}
	help.WriteString("\nThe other keys take effect at a restart and are edited in site.yaml. A serve\n" +
		"flag or variable for the key beats site.yaml; config set still saves the value.")
	return help.String()
}
