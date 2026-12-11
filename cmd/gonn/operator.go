package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"gonn/internal/sitefile"
)

func operatorCommand(site *string) *cobra.Command {
	operator := &cobra.Command{Use: "operator", Short: "Manage site-wide settings"}
	config := &cobra.Command{Use: "config", Short: "Manage the running site's configuration"}
	config.AddCommand(
		&cobra.Command{
			Use:   "show",
			Short: "Show the running site's active settings as YAML",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "config.show"})
			},
		},
		&cobra.Command{
			Use:   "set <setting> <value>",
			Short: "Validate, save, and activate a site setting",
			Long: "Set path-identity, mail-complaints-to, or a dotted YAML key under articles, transit, reader, management, or tls.\n" +
				"Paths under paths require a restart and are edited in site.yaml.",
			Example: "  gonn operator config set transit.implicit-tls 127.0.0.1:2563",
			Args:    cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runControlCommand(cmd, *site, controlRequest{Action: "config.set", Args: args})
			},
		},
	)
	operator.AddCommand(config, groupCommand(site), groupControlCommand(site), expiryCommand(site))
	return operator
}

func (s *controlServer) showConfig() (string, error) {
	data, err := yaml.Marshal(s.cfg)
	return string(data), err
}

func (s *controlServer) setConfig(args []string) (string, error) {
	if len(args) != 2 {
		return "", fmt.Errorf("config.set requires a setting and value")
	}
	cfg := s.cfg
	if err := applySiteSetting(&cfg, args[0], args[1]); err != nil {
		return "", err
	}
	if err := s.applySiteConfig(cfg, func() error {
		return sitefile.ReplaceYAML(sitefile.Path(s.site, siteFile), cfg)
	}); err != nil {
		return "", err
	}
	return "updated " + args[0] + "\n", nil
}

func applySiteSetting(cfg *siteConfig, name, value string) error {
	switch name {
	case "path-identity":
		cfg.PathIdentity = value
		return nil
	case "mail-complaints-to":
		cfg.MailComplaintsTo = value
		return nil
	}
	service, setting, _ := strings.Cut(name, ".")
	if service == "articles" {
		return applyArticleSetting(&cfg.Articles, setting, value)
	}
	var enabled *bool
	var address *string

	switch service {
	case "transit", "reader":
		settings := &cfg.Transit
		if service == "reader" {
			settings = &cfg.Reader
		}
		switch setting {
		case "enabled":
			enabled = &settings.Enabled
		case "implicit-tls":
			address = &settings.Implicit
		case "starttls":
			address = &settings.StartTLS
		}
	case "management":
		switch setting {
		case "enabled":
			enabled = &cfg.Management.Enabled
		case "address":
			address = &cfg.Management.Address
		}
	case "metrics":
		switch setting {
		case "enabled":
			enabled = &cfg.Metrics.Enabled
		case "address":
			address = &cfg.Metrics.Address
		case "token-file":
			address = &cfg.Metrics.TokenFile
		}
	case "tls":
		switch setting {
		case "certificate":
			address = &cfg.TLS.Certificate
		case "key":
			address = &cfg.TLS.Key
		}
	}

	if enabled != nil {
		flag, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%s requires a boolean: %w", name, err)
		}
		*enabled = flag
		return nil
	}
	if address != nil {
		*address = value
		return nil
	}
	return fmt.Errorf("unrecognized live site setting %q", name)
}

func applyArticleSetting(cfg *articleSettings, name, value string) error {
	switch name {
	case "max-bytes":
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("articles.max-bytes requires a byte count: %w", err)
		}
		cfg.MaxBytes = parsed
	case "crosspost-limit":
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("articles.crosspost-limit requires a group count: %w", err)
		}
		cfg.CrosspostLimit = parsed
	case "history-window":
		parsed, err := time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("articles.history-window requires a duration: %w", err)
		}
		cfg.HistoryWindow = parsed
	case "owner-withdrawal-window":
		parsed, err := time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("articles.owner-withdrawal-window requires a duration: %w", err)
		}
		cfg.OwnerWithdrawalWindow = parsed
	case "expire-at":
		cfg.ExpireAt = value
	default:
		return fmt.Errorf("unrecognized live site setting %q", "articles."+name)
	}
	return nil
}
