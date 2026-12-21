package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "gossamer",
		Short:         "Development server and build tool for Gossamer hybrid apps",
		Long:          "Gossamer is a lightweight Go backend for hybrid web/desktop applications.\nUse `gossamer serve` to develop and `gossamer build` to package.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.AddCommand(newServeCmd())
	cmd.AddCommand(newBuildCmd())
	return cmd
}
