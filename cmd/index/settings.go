package index

import (
	"context"
	"fmt"

	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var settingsCmd = &cobra.Command{
	Use:                "settings",
	Short:              "Show index settings information",
	Long:               "Show settings for an index or alias. Omit --name to use the saved selection.",
	Example:            "  escope index settings --name products",
	SilenceErrors:      true,
	DisableSuggestions: true,
	Args:               cobra.ExactArgs(0),
	RunE: func(cmd *cobra.Command, args []string) error {
		flagName, _ := cmd.Flags().GetString("name")
		name := resolveIndexName(flagName)

		if name == "" {
			return indexNameRequired()
		}

		return runIndexSettings(name)
	},
}

func runIndexSettings(indexName string) error {
	client := elastic.NewClientWrapper(connection.GetClient())
	indexService := services.NewIndexService(client)

	settings, err := util.ExecuteWithTimeout(func(ctx context.Context) ([]models.IndexSettingInfo, error) {
		return indexService.GetIndexSettings(ctx, indexName)
	})
	if err != nil {
		return err
	}

	if len(settings) == 0 {
		fmt.Printf("No settings found for index '%s'\n", indexName)
		return nil
	}

	headers := []string{"Setting", "Value"}
	multiple := settings[0].SourceIndex != settings[len(settings)-1].SourceIndex
	if multiple {
		headers = append(headers, "Index")
	}
	rows := make([][]string, 0, len(settings))

	for _, setting := range settings {
		row := []string{
			setting.Key,
			setting.Value,
		}
		if multiple {
			row = append(row, setting.SourceIndex)
		}
		rows = append(rows, row)
	}

	formatter := ui.NewGenericTableFormatter()
	fmt.Printf("\nIndex: %s\n\n", indexName)
	fmt.Print(formatter.FormatTable(headers, rows))
	fmt.Printf("Total: %d settings\n", len(settings))
	return nil
}

func init() {
	indexCmd.AddCommand(settingsCmd)
	settingsCmd.Flags().StringP("name", "n", "", "Index name (defaults to index from 'escope index use')")
}
