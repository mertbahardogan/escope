package node

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/cmd/cluster"
	"github.com/mertbahardogan/escope/cmd/core"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/models"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/services"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

func processorCount(count int) string {
	if count <= 0 {
		return constants.DashString
	}
	return strconv.Itoa(count)
}

const (
	metricHeap = "heap"
	metricDisk = "disk"
	roleAll    = "all"
)

func matchesRole(roles []string, role string) bool {
	return role == roleAll || slices.ContainsFunc(roles, func(r string) bool { return r == role || role == constants.NodeRoleData && models.IsDataRole(r) })
}

var role, metric string

var nodeCmd = &cobra.Command{
	Use:           "node",
	Args:          cobra.NoArgs,
	Short:         "Show node information with health summary and JVM heap details",
	Long:          "Read CPU, memory, heap and disk metrics from Elasticsearch. Use --metric vector-cache to rank nodes by the percentage of their page cache budget needed for all local vector searches and show remaining capacity. Logical CPUs are the processors visible to each node. Allocated CPUs are the processors Elasticsearch uses for sizing.",
	Example:       "  escope node --alias prod --role data --metric cpu\n  escope node --alias catalog --metric vector-cache",
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := elastic.NewClientWrapper(connection.GetClient())
		if metric == constants.VectorCacheMetric {
			ctx, cancel := util.CreateTimeoutContext()
			defer cancel()
			p, err := monitor.LoadVectorCache(ctx, client, nil)
			if err != nil {
				return err
			}
			p.Nodes = slices.DeleteFunc(p.Nodes, func(n monitor.VectorCacheNode) bool {
				return !matchesRole(n.Roles, role)
			})
			fmt.Fprint(cmd.OutOrStdout(), ui.FormatVectorCacheNodes(p))
			return nil
		}
		nodeService := services.NewNodeService(client)

		nodes, err := util.ExecuteWithTimeout(nodeService.GetNodesInfo)
		if err != nil {
			return err
		}

		get := func(node models.NodeInfo) float64 {
			raw := node.CPUPercent
			switch metric {
			case metricHeap:
				raw = node.HeapPercent
			case metricDisk:
				raw = node.DiskPercent
			case constants.MemoryField:
				raw = node.MemPercent
			}
			v, err := util.ParsePercentString(raw)
			if err != nil {
				return -1
			}
			return v
		}
		switch metric {
		case constants.CPUField, metricHeap, metricDisk, constants.MemoryField:
		default:
			return fmt.Errorf("unknown node metric %q", metric)
		}
		slices.SortStableFunc(nodes, func(a, b models.NodeInfo) int { return cmp.Compare(get(b), get(a)) })
		headers := []string{"Roles", "Logical CPUs", "Allocated", "CPU%", "Mem%", "Heap%", "Disk%", "Free Disk", "Total Disk", "Docs", "Heap Used", "Heap Max", "IP", "Name"}
		rows := make([][]string, 0, len(nodes))

		for _, node := range nodes {
			if !matchesRole(node.Roles, role) {
				continue
			}
			filteredRoles := node.Roles
			if slices.Contains(node.Roles, constants.NodeRoleData) {
				filteredRoles = slices.DeleteFunc(slices.Clone(node.Roles), func(r string) bool { return strings.HasPrefix(r, constants.NodeRoleDataPrefix) })
			}
			roles := constants.DashString
			if len(filteredRoles) > 0 {
				roles = strings.Join(filteredRoles, ",")
				if role != roleAll && slices.Contains(node.Roles, role) && strings.HasPrefix(role, constants.NodeRoleDataPrefix) {
					roles = role
				}
			}

			name := constants.DashString
			if node.Name != "" {
				name = node.Name
			}

			memPercent := constants.DashString
			if node.MemPercent != "" {
				memPercent = node.MemPercent
			}

			diskPercent := constants.DashString
			if node.DiskPercent != "" {
				diskPercent = node.DiskPercent
			}

			diskTotal := constants.DashString
			if node.DiskTotal != "" {
				diskTotal = node.DiskTotal
			}

			heapUsed := constants.DashString
			if node.HeapUsed != "" {
				heapUsed = node.HeapUsed
			}

			heapMax := constants.DashString
			if node.HeapMax != "" {
				heapMax = node.HeapMax
			}

			docsStr := util.FormatDocsCount(node.Documents)

			if len(heapUsed) > 10 {
				heapUsed = heapUsed[:7] + "..."
			}
			if len(heapMax) > 10 {
				heapMax = heapMax[:7] + "..."
			}

			row := []string{
				roles,
				processorCount(node.AvailableProcessors),
				processorCount(node.AllocatedProcessors),
				node.CPUPercent,
				memPercent,
				node.HeapPercent,
				diskPercent,
				node.DiskAvail,
				diskTotal,
				docsStr,
				heapUsed,
				heapMax,
				node.IP,
				name,
			}
			rows = append(rows, row)
		}

		formatter := ui.NewGenericTableFormatter()
		fmt.Print(formatter.FormatTable(headers, rows))
		fmt.Printf("Total: %d nodes\n", len(rows))
		return nil
	},
}

func init() {
	nodeCmd.Flags().StringVar(&role, "role", constants.NodeRoleData, "Elasticsearch node role or all")
	nodeCmd.Flags().StringVar(&metric, "metric", constants.CPUField, "Sort highest first by cpu, heap, memory, disk or vector-cache")
	nodeCmd.AddCommand(cluster.NewThreadsCommand())
	core.RootCmd.AddCommand(nodeCmd)
	nodeCmd.AddCommand(nodeDistCmd)
}
