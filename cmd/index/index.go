package index

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/cmd/sort"
	"github.com/mertbahardogan/escope/cmd/system"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var (
	indexName string
	topMode   bool
)

var indexCmd = &cobra.Command{
	Use:                "index",
	Short:              "Show index summary information",
	SilenceErrors:      true,
	DisableSuggestions: true,
	Args:               cobra.ExactArgs(0),
	Long:               "Show index metrics from two Elasticsearch samples, or monitor one index or alias with --top.",
	Example:            "  escope index --name orders --top",
	RunE: func(cmd *cobra.Command, args []string) error {
		indexName, _ := cmd.Flags().GetString("name")
		topMode, _ := cmd.Flags().GetBool("top")

		if indexName != "" {
			return runIndexDetail(indexName, topMode)
		}

		return runIndexList()
	},
}

func getIndexMetricsWithSnapshot(indexService services.IndexService, indexName string) (*models.IndexDetailInfo, error) {
	_, err := util.ExecuteWithTimeout(func(ctx context.Context) (*models.IndexDetailInfo, error) {
		return indexService.GetIndexDetailInfo(ctx, indexName)
	})
	if err != nil {
		return nil, err
	}

	time.Sleep(constants.DefaultInterval * time.Second)

	return util.ExecuteWithTimeout(func(ctx context.Context) (*models.IndexDetailInfo, error) {
		return indexService.GetIndexDetailInfo(ctx, indexName)
	})
}

func runIndexList() error {
	client := elastic.NewClientWrapper(connection.GetClient())
	indexService := services.NewIndexService(client)

	indices, err := util.ExecuteWithTimeout(indexService.GetAllIndexInfos)
	if err != nil {
		return fmt.Errorf("index info fetch failed: %w", err)
	}

	var filteredIndices []models.IndexInfo
	for _, idx := range indices {
		if !util.IsSystemIndex(idx.Name) {
			filteredIndices = append(filteredIndices, idx)
		}
	}

	var metricsMap map[string]models.IndexDetailInfo
	if len(filteredIndices) > 0 {
		read := func() (map[string]models.IndexDetailInfo, error) {
			ctx, cancel := util.CreateTimeoutContext()
			defer cancel()
			return indexService.GetIndexRates(ctx)
		}
		if _, err = read(); err == nil {
			time.Sleep(constants.DefaultInterval * time.Second)
			metricsMap, err = read()
		}
	}

	headers := []string{"Health", "Status", "Primary", "Replica", "Docs", "Size", "Alias", "Index", "Search Rate", "Index Rate", "Query Time", "Index Time"}
	rows := make([][]string, 0, len(filteredIndices))

	for _, index := range filteredIndices {
		docsCount := constants.DashString
		if index.DocsCount != "" {
			if count, err := strconv.ParseInt(index.DocsCount, 10, 64); err == nil {
				docsCount = util.FormatDocsCount(count)
			} else {
				docsCount = index.DocsCount
			}
		}

		metrics, ok := metricsMap[index.Name]
		if !ok {
			metrics = models.IndexDetailInfo{
				SearchRate: constants.DashString, IndexRate: constants.DashString,
				AvgQueryTime: constants.DashString, AvgIndexTime: constants.DashString,
			}
		}
		row := []string{
			index.Health,
			index.Status,
			index.Primary,
			index.Replica,
			docsCount,
			index.StoreSize,
			index.Alias,
			index.Name,
			metrics.SearchRate,
			metrics.IndexRate,
			metrics.AvgQueryTime,
			metrics.AvgIndexTime,
		}
		rows = append(rows, row)
	}

	formatter := ui.NewGenericTableFormatter()
	fmt.Print(formatter.FormatTable(headers, rows))
	fmt.Printf("Total: %d indices\n", len(filteredIndices))
	return err
}

func runIndexDetail(indexName string, topMode bool) error {
	client := elastic.NewClientWrapper(connection.GetClient())
	indexService := services.NewIndexService(client)
	formatter := ui.NewIndexDetailFormatter()

	if topMode {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt, syscall.SIGTERM)

		ticker := time.NewTicker(constants.DefaultInterval * time.Second)
		defer ticker.Stop()

		checkCount := 0

		if err := displayIndexDetail(indexService, formatter, indexName, &checkCount); err != nil {
			return err
		}

		for {
			select {
			case <-c:
				return nil
			case <-ticker.C:
				if err := displayIndexDetail(indexService, formatter, indexName, &checkCount); err != nil {
					return err
				}
			}
		}
	} else {
		detailInfo, err := getIndexMetricsWithSnapshot(indexService, indexName)
		if err != nil {
			return err
		}

		formatterInfo := &ui.IndexDetailInfo{
			Name:         detailInfo.Name,
			SearchRate:   detailInfo.SearchRate,
			IndexRate:    detailInfo.IndexRate,
			AvgQueryTime: detailInfo.AvgQueryTime,
			AvgIndexTime: detailInfo.AvgIndexTime,
			CheckCount:   0,
		}

		fmt.Print(formatter.FormatIndexDetail(formatterInfo))
		return nil
	}
}

func displayIndexDetail(indexService services.IndexService, formatter *ui.IndexDetailFormatter, indexName string, checkCount *int) error {
	*checkCount++

	if *checkCount == constants.FirstCheckCount {
		fmt.Print(constants.ANSIClearScreen)
	} else {
		fmt.Printf(constants.ANSIMoveUpFormat, constants.IndexDetailLineCount)
	}

	detailInfo, err := util.ExecuteWithTimeout(func(ctx context.Context) (*models.IndexDetailInfo, error) {
		return indexService.GetIndexDetailInfo(ctx, indexName)
	})
	if err != nil {
		return err
	}

	formatterInfo := &ui.IndexDetailInfo{
		Name:         detailInfo.Name,
		SearchRate:   detailInfo.SearchRate,
		IndexRate:    detailInfo.IndexRate,
		AvgQueryTime: detailInfo.AvgQueryTime,
		AvgIndexTime: detailInfo.AvgIndexTime,
		CheckCount:   *checkCount,
	}

	fmt.Print(formatter.FormatIndexDetail(formatterInfo))
	return nil
}

func init() {
	core.RootCmd.AddCommand(indexCmd)

	indexCmd.Flags().StringVarP(&indexName, "name", "n", "", "Show detailed information for specific index")
	indexCmd.Flags().BoolVarP(&topMode, "top", "t", false, "Continuously monitor index (like top command)")

	system.NewSystemCommand(indexCmd, "index")
	sort.NewSortCommand(indexCmd, "index")
}
