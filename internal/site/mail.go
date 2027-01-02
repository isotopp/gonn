package site

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/submission"
)

// MailSettings name the mail server gonn submits to. An empty Server turns
// mail off; with one, Username, PasswordFile and From are required.
type MailSettings struct {
	Server       string `yaml:"server,omitempty"`
	Username     string `yaml:"username,omitempty"`
	PasswordFile string `yaml:"password-file,omitempty"`
	// From is the site's own address, also the envelope sender.
	From string `yaml:"from,omitempty"`
	// Timeout limits a whole submission. Zero selects
	// submission.DefaultTimeout.
	Timeout time.Duration `yaml:"timeout,omitempty"`
	CAFile  string        `yaml:"ca-file,omitempty"`
}

func checkMailServer(name, text string) error {
	if text == "" {
		return nil
	}
	if _, err := submission.ServerAddress(text); err != nil {
		return fmt.Errorf("%s must be a host with an optional port, such as mail.example.net:587, or empty for none, not %q", name, text)
	}
	return nil
}

func checkMailUsername(name, text string) error {
	if strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return fmt.Errorf("%s must not contain control characters, unlike %q", name, text)
	}
	return nil
}

func checkMailFrom(name, text string) error {
	if text != "" && submission.CheckAddress(text) != nil {
		return fmt.Errorf("%s must be a plain mail address such as news@example.net, or empty for none, not %q", name, text)
	}
	return nil
}

func (m MailSettings) validate() error {
	if err := checkMailServer("mail.server", m.Server); err != nil {
		return err
	}
	if err := checkMailUsername("mail.username", m.Username); err != nil {
		return err
	}
	if err := checkMailFrom("mail.from", m.From); err != nil {
		return err
	}
	if m.Timeout < 0 {
		return errors.New("mail.timeout must be positive")
	}
	if m.Server == "" {
		return nil
	}
	for _, field := range []struct{ name, value string }{
		{"mail.username", m.Username}, {"mail.password-file", m.PasswordFile}, {"mail.from", m.From},
	} {
		if field.value == "" {
			return fmt.Errorf("%s is required when mail.server is set", field.name)
		}
	}
	return nil
}

// LoadMail returns the settings for submitting mail, with the password and
// the certificate authorities read from their files. It refuses a password
// file that group or others may read. Without mail.server it returns the
// zero value, which means mail is off, and a missing password file is no
// error.
func (cfg Config) LoadMail(site string) (submission.Settings, error) {
	m := cfg.Mail
	passwordFile := sitefile.Path(site, m.PasswordFile)
	if m.PasswordFile != "" {
		if err := sitefile.CheckPrivate(passwordFile); err != nil && (m.Server != "" || !errors.Is(err, fs.ErrNotExist)) {
			return submission.Settings{}, secretFileError("mail.password-file", err)
		}
	}
	if m.Server == "" {
		return submission.Settings{}, nil
	}
	address, err := submission.ServerAddress(m.Server)
	if err != nil {
		return submission.Settings{}, err
	}
	settings := submission.Settings{Address: address, Username: m.Username, From: m.From, Timeout: m.Timeout}
	if settings.Timeout == 0 {
		settings.Timeout = submission.DefaultTimeout
	}
	if settings.Password, err = readMailPassword(passwordFile); err != nil {
		return submission.Settings{}, secretFileError("mail.password-file", err)
	}
	if m.CAFile != "" {
		certificates, err := os.ReadFile(sitefile.Path(site, m.CAFile))
		if err != nil {
			return submission.Settings{}, err
		}
		settings.RootCAs = x509.NewCertPool()
		if !settings.RootCAs.AppendCertsFromPEM(certificates) {
			return submission.Settings{}, fmt.Errorf("mail.ca-file %s has no PEM certificate", sitefile.Path(site, m.CAFile))
		}
	}
	return settings, nil
}

// readMailPassword reads a file holding one line, the password.
func readMailPassword(path string) (submission.Password, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, password.MaxLength+3))
	if err != nil {
		return "", err
	}
	if line, ended := bytes.CutSuffix(data, []byte("\n")); ended {
		data = bytes.TrimSuffix(line, []byte("\r"))
	}
	if err := password.ValidateSecret(string(data)); err != nil {
		return "", err
	}
	return submission.Password(data), nil
}
