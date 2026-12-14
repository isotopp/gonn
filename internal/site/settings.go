package site

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Set changes the setting name, a top-level key or a dotted YAML key such
// as transit.implicit-tls, to value. It checks only that value has the
// setting's type; Validate checks the result.
func (cfg *Config) Set(name, value string) error {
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
		return cfg.Articles.set(setting, value)
	}
	var enabled *bool
	var address *string

	switch service {
	case "transit", "reader":
		settings := &cfg.Transit.NNTPSettings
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

func (cfg *ArticleSettings) set(name, value string) error {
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
