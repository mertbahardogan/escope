package analyze

import (
	"context"
	"fmt"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var analyzeCmd = &cobra.Command{
	Use:   "analyze [name] [text]",
	Short: "Analyze text using a mapped field, analyzer, tokenizer or normalizer",
	Long:  "Use --type field and --index to resolve a field's analyzer from its mapping. Use --type search for the field's search analyzer. An index is also required for a normalizer or a custom analyzer.",
	Example: `  escope analyze title "Hello World" --index orders --type field
  escope analyze sku "Laptop" --index example-v1 --type search
  escope analyze sku_parts "Café-Laptop_AB/0042" --index example-v1 --type tokenizer
  escope analyze standard "Hello World"
  escope analyze whitespace "Hello World" --type tokenizer`,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		analyzerName := args[0]
		text := args[1]

		analyzeType, _ := cmd.Flags().GetString("type")
		if analyzeType == "" {
			analyzeType = constants.AnalyzerField
		}

		index, _ := cmd.Flags().GetString(constants.IndexField)
		return runAnalyze(index, analyzerName, text, analyzeType)
	},
}

func runAnalyze(index, analyzerName, text string, analyzeType string) error {
	client := elastic.NewClientWrapper(connection.GetClient())
	analyzeService := services.NewAnalyzeService(client)

	result, err := util.ExecuteWithTimeout(func(ctx context.Context) (models.AnalyzeResult, error) {
		return analyzeService.AnalyzeText(ctx, index, analyzerName, text, analyzeType)
	})
	if err != nil {
		return err
	}

	// Display results using generic formatter
	if len(result.Tokens) == 0 {
		fmt.Println("No tokens generated")
		return nil
	}

	headers := []string{"Position", "Type", "Start", "End", "Token"}
	rows := make([][]string, 0, len(result.Tokens))

	for _, token := range result.Tokens {
		displayToken := token.Token
		if len(displayToken) > 40 {
			displayToken = token.Token[:37] + "..."
		}

		displayType := token.Type
		if len(displayType) > 15 {
			displayType = token.Type[:12] + "..."
		}

		row := []string{
			fmt.Sprintf("%d", token.Position),
			displayType,
			fmt.Sprintf("%d", token.StartOffset),
			fmt.Sprintf("%d", token.EndOffset),
			displayToken,
		}
		rows = append(rows, row)
	}

	formatter := ui.NewGenericTableFormatter()
	fmt.Print(formatter.FormatTable(headers, rows))
	return nil
}

func init() {
	analyzeCmd.Flags().String("type", constants.AnalyzerField, "Analysis type (field, search, analyzer, tokenizer or normalizer)")
	analyzeCmd.Flags().StringP(constants.IndexField, "n", "", "Index for mapped fields and custom analysis")
	core.RootCmd.AddCommand(analyzeCmd)
}
