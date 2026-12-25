package calculator

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/indexsession"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func init() {
	var in calculator.Inputs
	var encoding, index, selected string
	var live, all bool
	cmd := &cobra.Command{
		Use:   "knn",
		Short: "Estimate HNSW storage, page cache and RAM per data node",
		Long:  "Use --all-indices to compare all vector indices sharing each node’s page cache, including local replicas. Live checks reserve 10% of the smallest owner’s RAM up to 2 GiB per node. Override this with --reserve-gib. Use --index for measured file sizes and cache estimates on current shard owners. --from-cluster uses the default index saved in the host config file by host URL. --field selects an HNSW field for projections. Without a live source, plan float-vector HNSW offline. Offline estimates use the busiest data node, equal-sized shards and a heap of half RAM capped at 31 GiB. Full storage includes originals and all replicas. RAM targets round up to whole GiB.",
		Example: `  escope calculator knn --documents 10000000 --dimensions 768 --quantization int8 --primary-gib 90
  escope calculator knn --alias catalog --all-indices
  escope calculator knn --alias catalog --index example-v1
  escope calc knn --dimensions 1024 --quantization bbq --m 32 --vectors-per-doc 2 --ram-gib 32`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if all || live || index != "" || selected != "" {
				if err := connection.ApplyPersistentConnection(cmd); err != nil {
					return err
				}
				var reserve *float64
				if cmd.Flags().Changed(constants.ReserveGiBFlag) {
					reserve = &in.ReserveGiB
				}
				if all {
					ctx, cancel := util.CreateTimeoutContext()
					defer cancel()
					p, err := monitor.LoadVectorCache(ctx, elastic.NewClientWrapper(connection.GetClient()), reserve)
					if err != nil {
						return err
					}
					fmt.Fprint(cmd.OutOrStdout(), ui.FormatVectorCache(p, ""))
					return nil
				}
				if index == "" {
					index, _ = indexsession.ReadSelectedIndex()
				}
				p, err := indexSizing(index, selected, reserve)
				if err != nil {
					return err
				}
				fmt.Fprint(cmd.OutOrStdout(), ui.FormatIndexSizing(p))
				model := p.Inputs
				flags := cmd.Flags()
				edits := false
				for name, apply := range map[string]func(){
					"dimensions":       func() { model.Dimensions = in.Dimensions },
					"quantization":     func() {},
					"m":                func() { model.M = in.M },
					"documents":        func() { model.Documents = in.Documents },
					"vectors-per-doc":  func() { model.VectorsPerDoc = in.VectorsPerDoc },
					"data-nodes":       func() { model.DataNodes = in.DataNodes },
					"shards":           func() { model.Shards = in.Shards },
					"replicas":         func() { model.ReplicasPerShard = in.ReplicasPerShard },
					"primary-gib":      func() { model.GBSize = in.GBSize; model.IncludesVectors = in.IncludesVectors },
					"includes-vectors": func() { model.IncludesVectors = in.IncludesVectors },
					"ram-gib":          func() { model.RAMGiBPerDataNode = in.RAMGiBPerDataNode },
					"disk-gib":         func() { model.DiskGiBPerDataNode = in.DiskGiBPerDataNode },
				} {
					if flags.Changed(name) {
						edits = true
						apply()
					}
				}
				if !edits {
					return nil
				}
				if !flags.Changed("quantization") {
					encoding = calculator.Quantization[model.Bits]
				}
				in = model
				fmt.Fprintln(cmd.OutOrStdout(), "Editable projection ·", p.Selected)
			}
			in.Bits = -1
			for bits, name := range calculator.Quantization {
				if strings.EqualFold(encoding, name) {
					in.Bits = bits
				}
			}
			if in.Dimensions == 0 {
				return errors.New("kNN requires positive dimensions")
			}
			plan, msg := calculator.ParseFields(in.Fields())
			if msg != "" {
				return errors.New(msg)
			}
			res := calculator.Compute(plan)
			rows := ui.KNNRows(plan, res)
			if res.KNN.FullPerNodeGiB > plan.DiskGiBPerDataNode {
				rows = append(rows, []string{"Disk capacity", "Insufficient on the busiest node"})
			}
			fmt.Fprint(cmd.OutOrStdout(), ui.NewGenericTableFormatter().FormatTable([]string{"Estimate", "Value"}, rows))
			return nil
		},
	}
	defaults, _ := calculator.ParseFields(calculator.DefaultFields())
	flags := cmd.Flags()
	flags.StringVar(&index, constants.IndexField, "", "Show live page cache fit for an index or alias")
	flags.StringVar(&selected, constants.CalculatorFieldFlag, "", "Mapped HNSW field for a projection (path or index/path)")
	flags.BoolVar(&live, "from-cluster", false, "Load the saved default index for this connection")
	flags.IntVar(&in.Dimensions, "dimensions", calculator.DefaultDimensions, "Float dimensions per vector")
	flags.StringVar(&encoding, "quantization", calculator.Quantization[defaults.Bits], "Vector encoding (none, int8, int4, bbq)")
	flags.IntVar(&in.M, "m", defaults.M, "HNSW connections per vector")
	flags.IntVar(&in.VectorsPerDoc, "vectors-per-doc", defaults.VectorsPerDoc, "Vectors per document")
	flags.Int64Var(&in.Documents, "documents", defaults.Documents, "Primary document count")
	flags.IntVar(&in.DataNodes, "data-nodes", defaults.DataNodes, "Data nodes")
	flags.IntVar(&in.Shards, "shards", defaults.Shards, "Primary shards")
	flags.IntVar(&in.ReplicasPerShard, "replicas", defaults.ReplicasPerShard, "Replicas per shard")
	flags.Float64Var(&in.GBSize, "primary-gib", 0, "Primary data size excluding vector files (GiB)")
	flags.BoolVar(&in.IncludesVectors, "includes-vectors", false, "Primary size already includes vector files")
	flags.Float64Var(&in.RAMGiBPerDataNode, "ram-gib", defaults.RAMGiBPerDataNode, "RAM per data node (GiB)")
	flags.Float64Var(&in.DiskGiBPerDataNode, "disk-gib", defaults.DiskGiBPerDataNode, "Disk per data node (GiB)")
	flags.Float64Var(&in.ReserveGiB, constants.ReserveGiBFlag, defaults.ReserveGiB, "Per-node reserve in GiB (adaptive for live data)")
	flags.BoolVar(&all, constants.AllIndicesFlag, false, "Check all vector indices sharing each node’s page cache")
	flags.VisitAll(func(f *pflag.Flag) {
		if f.Name != constants.AllIndicesFlag && f.Name != constants.ReserveGiBFlag {
			cmd.MarkFlagsMutuallyExclusive(constants.AllIndicesFlag, f.Name)
		}
	})
	calculatorCmd.AddCommand(cmd)
}
