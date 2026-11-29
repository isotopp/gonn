package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := command().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "gonn:", err)
		os.Exit(1)
	}
}

func command() *cobra.Command {
	var site, cert, key string
	root := &cobra.Command{
		Use:           "gonn",
		Short:         "Run and administer a Usenet site",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&site, "site", ".", "site directory")

	init := &cobra.Command{
		Use:   "init",
		Short: "Initialize a site",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return initSite(site, cert, key)
		},
	}
	init.Flags().StringVar(&cert, "tls-cert", "", "path to an existing PEM certificate chain")
	init.Flags().StringVar(&key, "tls-key", "", "path to the matching PEM private key")

	serve := &cobra.Command{
		Use:   "serve",
		Short: "Run the site in the foreground",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := readSite(site)
			if err != nil {
				return err
			}
			if _, err := cfg.loadCertificate(site); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "gonn ready")
			<-cmd.Context().Done()
			return nil
		},
	}
	root.AddCommand(init, serve)
	return root
}
