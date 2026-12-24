package cluster

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/ui"
	"github.com/mertbahardogan/escope/internal/util"
	"github.com/spf13/cobra"
)

func bytes(v *float64) string {
	if v == nil || *v < 0 {
		return missing
	}
	return util.FormatBytes(int64(*v))
}

func number(v *float64) string {
	if v == nil || *v < 0 {
		return missing
	}
	return fmt.Sprintf("%.0f", *v)
}

func rate(now, before *float64, seconds float64) string {
	if seconds <= 0 || now == nil || before == nil || *now < *before {
		return missing
	}
	return fmt.Sprintf("%.2f", (*now-*before)/seconds)
}

func cacheRows(s, prev *monitor.Snapshot, filter string) (memory, caches, files [][]string) {
	if prev == nil || prev.ClusterUUID != s.ClusterUUID {
		prev = &monitor.Snapshot{}
	}
	elapsed := float64(s.At-prev.At) / float64(time.Second/time.Millisecond)
	addFiles := func(label string, v *monitor.VectorStats) {
		if v == nil || (v.Count == nil || *v.Count == 0) && (v.FileBytes == nil || *v.FileBytes == 0) {
			return
		}
		files = append(files, []string{label, number(v.Count), bytes(v.FileBytes), bytes(v.GraphBytes), bytes(v.DataBytes), bytes(v.QuantizedBytes), bytes(v.BinaryBytes)})
	}
	indices := map[string]bool{}
	for _, shard := range s.Shards {
		if shard.Node == filter {
			indices[shard.Index] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Activity)) {
		if filter != "" && name != filter {
			continue
		}
		a, b := s.Activity[name], prev.Activity[name]
		if a.UptimeMS != nil && b.UptimeMS != nil && *a.UptimeMS < *b.UptimeMS {
			b = monitor.Activity{}
		}
		outside := missing
		if a.RAMBytes != nil && a.HeapMaxBytes != nil {
			outside = util.FormatBytes(int64(max(0, *a.RAMBytes-*a.HeapMaxBytes)))
		}
		memory = append(memory, []string{name, bytes(a.RAMBytes), bytes(a.HeapMaxBytes), outside, bytes(a.FreeBytes), rate(a.ReadKB, b.ReadKB, elapsed), rate(a.ReadOps, b.ReadOps, elapsed)})
		addFiles(name, a.Vectors)
		for _, c := range []struct {
			label    string
			cur, old *monitor.CacheStats
		}{{"Query", a.QueryCache, b.QueryCache}, {"Request", a.RequestCache, b.RequestCache}, {"Field data", a.FieldData, b.FieldData}} {
			v := c.cur
			if v == nil {
				continue
			}
			if c.old == nil {
				c.old = &monitor.CacheStats{}
			}
			hit := missing
			if v.Hits != nil && v.Misses != nil && *v.Hits+*v.Misses > 0 {
				hit = percent(*v.Hits * 100 / (*v.Hits + *v.Misses))
			}
			caches = append(caches, []string{name, c.label, bytes(v.Bytes), hit, number(v.Hits), number(v.Misses), number(v.Evictions), rate(v.Evictions, c.old.Evictions, elapsed)})
		}
	}
	for _, index := range slices.Sorted(maps.Keys(s.Traffic)) {
		if filter == "" || indices[index] {
			addFiles(index, s.Traffic[index].Vectors)
		}
	}
	return memory, caches, files
}

const maxVectorCacheFlag = "max-vector-cache"

func init() {
	var node string
	var maxVectorCache bool
	var sample sampling
	cmd := &cobra.Command{
		Use:     "caches",
		Aliases: []string{"cache"},
		Args:    cobra.NoArgs,
		Short:   "Compare node memory, vector files and Elasticsearch caches",
		Long:    "Compare the combined search and full store sizes of all local vector indices against each node’s estimated page cache budget. Use --max-vector-cache to show the local index breakdown of the node with the highest vector search percentage in each sample. RAM outside the heap is shared with native memory. OS page cache residency and eviction counts are unavailable. Elasticsearch cache counters are cumulative. Rates need at least two samples.",
		Example: `  escope cluster caches --samples 2 --interval 2s
  escope cluster caches --node catalog-a --alias catalog
  escope cluster caches --max-vector-cache --alias catalog`,
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := targets(cmd, false)
			if err != nil {
				return err
			}
			t := list[0]
			w := cmd.OutOrStdout()
			table := ui.NewGenericTableFormatter()
			return sample.run(cmd.Context(), func() error {
				prev := t.Snapshot
				if err := t.read(); err != nil {
					return err
				}
				if maxVectorCache {
					p := t.Snapshot.VectorCache
					if p == nil || p.MaxSearchPercent == nil {
						fmt.Fprintln(w, "No vector page cache percentage available.")
						return nil
					}
					fmt.Fprint(w, ui.FormatVectorCache(p, p.MaxSearchNode))
					return nil
				}
				memory, caches, files := cacheRows(t.Snapshot, prev, node)
				if len(memory) == 0 {
					return fmt.Errorf("no matching node statistics for %q", node)
				}
				fmt.Fprint(w, table.FormatTable([]string{"Node", "RAM limit", "Max heap", "Outside heap", "OS free", "Read KiB/s", "Reads/s"}, memory))
				if len(files) > 0 && t.Snapshot.VectorCache == nil {
					fmt.Fprintln(w, "Shared page cache estimate unavailable.")
				} else {
					fmt.Fprint(w, ui.FormatVectorCache(t.Snapshot.VectorCache, node))
				}
				if len(files) > 0 {
					fmt.Fprint(w, table.FormatTable([]string{"Node or index", "Vectors", "Files", "Graph", "Data", "Scalar", "Binary"}, files))
				}
				if len(caches) > 0 {
					fmt.Fprint(w, table.FormatTable([]string{"Node", "Cache", "Memory", "Hit rate", "Hits", "Misses", "Evictions", "Evictions/s"}, caches))
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&node, "node", "", "Restrict to a node name and the indices it hosts")
	cmd.Flags().BoolVar(&maxVectorCache, maxVectorCacheFlag, false, "Show the node with the highest vector search share of its page cache budget")
	cmd.MarkFlagsMutuallyExclusive("node", maxVectorCacheFlag)
	sample.flags(cmd)
	clusterCmd.AddCommand(cmd)
}
