package main

import "github.com/spf13/cobra"

func newRootCmd(deps dependencies) *cobra.Command {
	app := &cliApp{deps: deps}

	rootCmd := &cobra.Command{
		Use:          "the-red",
		SilenceUsage: true,
	}

	depotCmd := &cobra.Command{Use: "depot"}
	var depotFile string
	importDepotCmd := &cobra.Command{
		Use: "import",
		RunE: func(cmd *cobra.Command, args []string) error {
			return app.importDepot(cmd, depotFile)
		},
	}
	importDepotCmd.Flags().StringVar(&depotFile, "file", "", "")
	must(importDepotCmd.MarkFlagRequired("file"))
	depotCmd.AddCommand(importDepotCmd)
	rootCmd.AddCommand(depotCmd)

	rootCmd.AddCommand(&cobra.Command{
		Use:  "folders",
		RunE: app.listFolders,
	})

	rootCmd.AddCommand(&cobra.Command{
		Use:  "files <folder>",
		Args: cobra.ExactArgs(1),
		RunE: app.listFiles,
	})

	indexCmd := &cobra.Command{Use: "index"}

	var singleFolder string
	indexSingleCmd := &cobra.Command{
		Use: "single",
		RunE: func(cmd *cobra.Command, args []string) error {
			return app.indexSingle(cmd, singleFolder)
		},
	}
	indexSingleCmd.Flags().StringVar(&singleFolder, "folder", "", "")
	must(indexSingleCmd.MarkFlagRequired("folder"))

	var multipleFolder string
	indexMultipleCmd := &cobra.Command{
		Use: "multiple",
		RunE: func(cmd *cobra.Command, args []string) error {
			return app.indexMultiple(cmd, multipleFolder)
		},
	}
	indexMultipleCmd.Flags().StringVar(&multipleFolder, "folder", "", "")
	must(indexMultipleCmd.MarkFlagRequired("folder"))

	indexAllCmd := &cobra.Command{
		Use:  "all",
		RunE: app.indexAll,
	}

	indexCmd.AddCommand(indexMultipleCmd, indexSingleCmd, indexAllCmd)
	rootCmd.AddCommand(indexCmd)

	return rootCmd
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
