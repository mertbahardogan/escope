package termvectors

import (
	"context"
	"fmt"
	"strings"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var termvectorsCmd = &cobra.Command{
	Use:           "termvectors [index] [document_id] [term]",
	Short:         "Analyze term vectors and search terms in fields",
	Long:          "Inspect term vectors for a document. Supply an optional term to search the selected fields.",
	Example:       "  escope termvectors products 1 --fields title,description",
	SilenceErrors: true,
	Args:          cobra.RangeArgs(2, 3),
	RunE: func(cmd *cobra.Command, args []string) error {
		indexName := args[0]
		documentID := args[1]

		fieldsFlag, _ := cmd.Flags().GetString("fields")
		var fields []string
		if fieldsFlag != "" {
			fields = strings.Split(fieldsFlag, ",")
		}

		if len(args) == 3 {
			searchTerm := args[2]
			return runDocumentTermSearch(indexName, documentID, fields, searchTerm)
		} else {
			return runDocumentTermvectors(indexName, documentID, fields)
		}
	},
}

func runDocumentTermvectors(indexName, documentID string, fields []string) error {
	client := elastic.NewClientWrapper(connection.GetClient())
	termvectorsService := services.NewTermvectorsService(client)

	termInfos, err := util.ExecuteWithTimeout(func(ctx context.Context) ([]models.TermInfo, error) {
		return termvectorsService.GetDocumentTermvectors(ctx, indexName, documentID, fields)
	})
	if err != nil {
		return err
	}

	formatter := ui.NewTermvectorsFormatter()
	fmt.Print(formatter.FormatSummary(termInfos))
	fmt.Print(formatter.FormatTermvectorsTable(termInfos))
	return nil
}

func runDocumentTermSearch(indexName, documentID string, fields []string, searchTerm string) error {
	client := elastic.NewClientWrapper(connection.GetClient())
	termvectorsService := services.NewTermvectorsService(client)

	termInfos, err := util.ExecuteWithTimeout(func(ctx context.Context) ([]models.TermInfo, error) {
		return termvectorsService.GetDocumentTermvectors(ctx, indexName, documentID, fields)
	})
	if err != nil {
		return err
	}

	formatter := ui.NewTermvectorsFormatter()
	fmt.Print(formatter.FormatTermSearchResult(termInfos, searchTerm))
	return nil
}

func init() {
	termvectorsCmd.Flags().String("fields", "", "Fields to analyze (comma-separated)")
	core.RootCmd.AddCommand(termvectorsCmd)
}
