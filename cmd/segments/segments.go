package segments

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/cmd/util"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	internalUtil "github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

var segmentsCmd = &cobra.Command{
	Use:           "segments",
	Short:         "Show segment analysis and optimization recommendations",
	Long:          "Review segment counts, memory use and estimated average segment sizes by index.",
	Example:       "  escope segments",
	Args:          cobra.NoArgs,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		segmentsService := services.NewSegmentsService(client)

		segments, err := internalUtil.ExecuteWithTimeout(segmentsService.GetSegmentsInfo)
		if err != nil {
			return err
		}

		var filteredSegments []models.SegmentInfo
		for _, seg := range segments {
			if !util.IsSystemIndex(seg.Index) {
				filteredSegments = append(filteredSegments, seg)
			}
		}

		if len(filteredSegments) == 0 {
			fmt.Println("No indices found with segments")
			return nil
		}

		headers := []string{"Segments", "Memory", "Avg Mem/Seg", "Store", "Est. Size/Seg", "Index"}
		rows := make([][]string, 0, len(filteredSegments))
		sort.Slice(filteredSegments, func(i, j int) bool {
			if filteredSegments[i].SegmentCount == filteredSegments[j].SegmentCount {
				return filteredSegments[i].Index < filteredSegments[j].Index
			}
			return filteredSegments[i].SegmentCount > filteredSegments[j].SegmentCount
		})
		for _, seg := range filteredSegments {
			memory, size := constants.DashString, constants.DashString
			if seg.SegmentCount > 0 {
				memory = util.FormatBytes(seg.SizeBytes / int64(seg.SegmentCount))
				if seg.StoreBytes > 0 {
					size = util.FormatBytes(seg.StoreBytes / int64(seg.SegmentCount))
				}
			}
			rows = append(rows, []string{strconv.Itoa(seg.SegmentCount), util.FormatBytes(seg.SizeBytes), memory, util.FormatBytes(seg.StoreBytes), size, seg.Index})
		}

		formatter := ui.NewGenericTableFormatter()
		fmt.Print(formatter.FormatTable(headers, rows))
		return nil
	},
}

func init() {
	core.RootCmd.AddCommand(segmentsCmd)
}
