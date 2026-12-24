package lucene

import (
	"context"
	"fmt"
	"sort"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var indexName string

var luceneCmd = &cobra.Command{
	Use:           "lucene",
	Short:         "Show detailed Lucene segment and inverted index information",
	Long:          "Inspect Lucene statistics for the cluster or select one index with --name.",
	Example:       "  escope lucene --name products",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		luceneService := services.NewLuceneService(client)

		var filteredStats []models.LuceneStats

		if indexName != "" {
			// Fetch stats for specific index (works with both alias and real index name)
			stat, err := util.ExecuteWithTimeout(func(ctx context.Context) (*models.LuceneStats, error) {
				return luceneService.GetLuceneStatsForIndex(ctx, indexName)
			})
			if err != nil {
				return err
			}
			filteredStats = append(filteredStats, *stat)
		} else {
			// Fetch all indices
			luceneStats, err := util.ExecuteWithTimeout(luceneService.GetLuceneStats)
			if err != nil {
				return err
			}

			// Filter out system indices
			for _, stat := range luceneStats {
				if !util.IsSystemIndex(stat.IndexName) {
					filteredStats = append(filteredStats, stat)
				}
			}
		}

		sort.Slice(filteredStats, func(i, j int) bool {
			return filteredStats[i].SegmentMemoryBytes > filteredStats[j].SegmentMemoryBytes
		})

		headers := []string{"Segments", "Total Memory", "Terms Memory", "Stored Memory", "DocValues", "Index"}
		rows := make([][]string, 0, len(filteredStats))

		for _, stat := range filteredStats {
			row := []string{
				fmt.Sprintf("%d", stat.SegmentCount),
				stat.SegmentMemory,
				stat.TermsMemory,
				stat.StoredMemory,
				stat.DocValuesMemory,
				stat.IndexName,
			}
			rows = append(rows, row)
		}

		formatter := ui.NewGenericTableFormatter()
		fmt.Print(formatter.FormatTable(headers, rows))

		if indexName != "" && len(filteredStats) > 0 {
			for _, stat := range filteredStats {
				fmt.Printf("\n# Index: %s\n", stat.IndexName)
				fmt.Printf("   Segments: %d\n", stat.SegmentCount)
				fmt.Printf("   Total Memory: %s\n", stat.SegmentMemory)
				fmt.Printf("   Index Memory: %s\n", stat.IndexMemory)

				fmt.Println("   Memory Breakdown:")
				fmt.Printf("     • Terms (Inverted Index): %s\n", stat.TermsMemory)
				fmt.Printf("     • Stored Fields: %s\n", stat.StoredMemory)
				fmt.Printf("     • DocValues: %s\n", stat.DocValuesMemory)
				fmt.Printf("     • Points (Numeric): %s\n", stat.PointsMemory)
				fmt.Printf("     • Norms: %s\n", stat.NormsMemory)
				fmt.Printf("     • Fixed BitSet: %s\n", stat.FixedBitSetMemory)
				fmt.Printf("     • Version Map: %s\n", stat.VersionMapMemory)

				if stat.MaxUnsafeAutoIDTimestamp > 0 {
					fmt.Printf("   Max Auto-ID Timestamp: %d\n", stat.MaxUnsafeAutoIDTimestamp)
				}
			}
		}
		return nil
	},
}

func init() {
	core.RootCmd.AddCommand(luceneCmd)
	luceneCmd.Flags().StringVarP(&indexName, "name", "n", "", "Show detailed breakdown for specific index")
}
