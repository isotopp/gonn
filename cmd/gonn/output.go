package main

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
)

// The global --output flag selects the form of a command's output. A
// command that supports JSON is marked with withJSONOutput and sends its
// request with runStructuredCommand: the daemon answers with the reply's
// data only, and the client prints that data as text or as JSON, so the
// two forms cannot disagree. Every other command refuses --output json
// before it contacts the daemon.
const (
	outputFlag           = "output"
	outputText           = "text"
	outputJSON           = "json"
	jsonOutputAnnotation = "gonn/json-output"
)

// outputFormat is the value of --output: text or json.
type outputFormat string

func (f *outputFormat) String() string { return string(*f) }
func (f *outputFormat) Type() string   { return "format" }

func (f *outputFormat) Set(value string) error {
	if value != outputText && value != outputJSON {
		return errors.New("must be text or json")
	}
	*f = outputFormat(value)
	return nil
}

// addOutputFlag adds --output to root, for every command.
func addOutputFlag(root *cobra.Command) {
	format := outputFormat(outputText)
	root.PersistentFlags().Var(&format, outputFlag, "output format: text, or json for the commands that support it")
}

// withJSONOutput marks cmd as a command that prints JSON with --output
// json. Its RunE uses runStructuredCommand.
func withJSONOutput(cmd *cobra.Command) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[jsonOutputAnnotation] = "yes"
	return cmd
}

// checkOutput refuses --output json for a command not marked with
// withJSONOutput. The root's persistent pre-run calls it, so it runs
// before any command does its work.
func checkOutput(cmd *cobra.Command) error {
	if selectedOutput(cmd) == outputJSON && cmd.Annotations[jsonOutputAnnotation] == "" {
		return usageErrorf("--output json is not supported by %s", cmd.CommandPath())
	}
	return nil
}

func selectedOutput(cmd *cobra.Command) string {
	if flag := cmd.Flag(outputFlag); flag != nil {
		return flag.Value.String()
	}
	return outputText
}

// textReply is the data of a structured reply, which formats its own text
// form.
type textReply interface {
	Text() string
}

// runStructuredCommand sends req and prints the data of the reply, of
// type R, in the form --output selects.
func runStructuredCommand[R textReply](cmd *cobra.Command, site string, req control.Request) error {
	reply, err := structuredReply[R](cmd, site, req)
	if err != nil {
		return err
	}
	return printReply(cmd, reply)
}

// printReply prints the data of a reply in the form --output selects.
func printReply(cmd *cobra.Command, reply textReply) error {
	if selectedOutput(cmd) == outputText {
		_, err := fmt.Fprint(cmd.OutOrStdout(), reply.Text())
		return err
	}
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(reply)
}

// structuredReply sends req and returns the data of the reply, of type R.
// cmd names the command in the error for a daemon that sends no data.
func structuredReply[R any](cmd *cobra.Command, site string, req control.Request) (R, error) {
	var reply R
	resp, err := exchangeControl(cmd.Context(), site, req)
	if err != nil {
		return reply, err
	}
	if len(resp.Data) == 0 {
		return reply, fmt.Errorf("the running site sent no data for %s; it runs an older gonn than this one, so restart it with this binary", cmd.CommandPath())
	}
	if err := json.Unmarshal(resp.Data, &reply); err != nil {
		return reply, fmt.Errorf("read the reply of the running site: %w", err)
	}
	return reply, nil
}
