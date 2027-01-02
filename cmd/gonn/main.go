package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/site"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, command(), os.Args[1:], os.Stderr)
	stop()
	os.Exit(code)
}

func command() *cobra.Command {
	var siteDir, storage, cert, key string
	root := &cobra.Command{
		Use:           "gonn",
		Short:         "Run and administer a Usenet site",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&siteDir, "site", "", "site directory (default $GONN_SITE, else .)")
	addOutputFlag(root)
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := checkOutput(cmd); err != nil {
			return err
		}
		source := resolveSite(&siteDir, root.PersistentFlags().Changed("site"))
		cmd.SetContext(withSiteSource(cmd.Context(), source))
		return nil
	}

	init := &cobra.Command{
		Use:   "init",
		Short: "Initialize a site",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Such as from an unset shell variable. The data must not end up
			// in the site directory unnoticed.
			if storage == "" && cmd.Flags().Changed("storage") {
				return usageErrorf("--storage needs a path")
			}
			return site.Init(siteDir, storage, cert, key)
		},
	}
	init.Flags().StringVar(&storage, "storage", "", "storage directory for all data, missing or empty (default storage in the site directory)")
	init.Flags().StringVar(&cert, "tls-cert", "", "path to an existing PEM certificate chain")
	init.Flags().StringVar(&key, "tls-key", "", "path to the matching PEM private key")

	serve := &cobra.Command{
		Use:   "serve",
		Short: "Run the site in the foreground",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serveSite(cmd.Context(), siteDir, settingFlags(cmd), cmd.OutOrStdout())
		},
	}
	addSettingFlags(serve)
	root.AddCommand(init, serve, versionCommand())
	root.AddCommand(controlCommands(&siteDir)...)
	markUsageErrors(root)
	return root
}
