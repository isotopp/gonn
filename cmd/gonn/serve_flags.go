package main

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/site"
)

// addSettingFlags gives serve one flag per entry of the settings table,
// named by the setting's site.yaml key and taking its syntax. A flag beats
// the setting's variable and site.yaml; site.RuntimeFrom parses it.
func addSettingFlags(serve *cobra.Command) {
	for _, setting := range site.Settings() {
		usage := setting.Description + " Also " + setting.Env + ", or site.yaml"
		if setting.Default != "" {
			usage += "; default " + setting.Default
		}
		serve.Flags().Var(&settingFlag{kind: setting.Kind}, setting.Key, usage)
		if setting.Kind == site.Bool {
			// --nntp.enabled alone means true, as for any boolean flag.
			serve.Flags().Lookup(setting.Key).NoOptDefVal = "true"
		}
	}
}

// settingFlags looks up the setting flags given on the command line.
func settingFlags(serve *cobra.Command) site.Lookup {
	return func(key string) (string, bool) {
		flag := serve.Flags().Lookup(key)
		if flag == nil || !flag.Changed {
			return "", false
		}
		return flag.Value.String(), true
	}
}

// settingFlag holds a setting flag's text; the settings table parses it,
// so its error names the flag the same way as the other sources.
type settingFlag struct {
	kind  site.Kind
	value string
}

func (f *settingFlag) String() string     { return f.value }
func (f *settingFlag) Set(v string) error { f.value = v; return nil }

// Type names the syntax in the help, such as size; "or 0" stays in the
// description. A boolean is "bool", which the help does not show.
func (f *settingFlag) Type() string {
	if f.kind == site.Bool {
		return "bool"
	}
	kind, _, _ := strings.Cut(f.kind.String(), " ")
	return kind
}
