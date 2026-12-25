package monitor

import "github.com/mertbahardogan/escope/internal/constants"

type CacheReading struct {
	ID, Name      string
	SearchPercent *float64
	NoBudget      bool `json:",omitempty"`
}

type CacheSample struct {
	At               int64
	ClusterName      string
	MaxSearchPercent *float64
	MaxSearchNode    string
	Nodes            []CacheReading
	Error            string `json:",omitempty"`
}

func (v *VectorCache) Sample(at int64, node string) CacheSample {
	s := CacheSample{At: at}
	if v == nil {
		return s
	}
	s.ClusterName = v.ClusterName
	s.MaxSearchPercent, s.MaxSearchNode = v.MaxSearchPercent, v.MaxSearchNode
	for _, n := range v.Nodes {
		if node == "" || n.ID == node || n.Name == node {
			s.Nodes = append(s.Nodes, CacheReading{ID: n.ID, Name: n.Name, SearchPercent: n.SearchPercent, NoBudget: n.SearchPercent == nil && n.SearchShortfall > 0})
		}
	}
	return s
}

type CacheHistory []CacheSample

func (h *CacheHistory) Add(s CacheSample) {
	if len(*h) > 0 {
		prev := (*h)[len(*h)-1]
		if s.ClusterName == "" {
			s.ClusterName = prev.ClusterName
		} else if prev.ClusterName != "" && prev.ClusterName != s.ClusterName {
			*h = nil
		}
	}
	if len(*h) == constants.CacheHistoryLimit {
		*h = (*h)[1:]
	}
	*h = append(*h, s)
}
