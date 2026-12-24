package models

type DiskUsage struct {
	Shards struct {
		Total      int `json:"total"`
		Successful int `json:"successful"`
		Failed     int `json:"failed"`
	}
	Indices map[string]IndexDiskUsage
}

type IndexDiskUsage struct {
	Store     int64                     `json:"store_size_in_bytes"`
	AllFields FieldDiskUsage            `json:"all_fields"`
	Fields    map[string]FieldDiskUsage `json:"fields"`
}

type FieldDiskUsage struct {
	Total    int64 `json:"total_in_bytes"`
	Inverted struct {
		Total int64 `json:"total_in_bytes"`
	} `json:"inverted_index"`
	Stored      int64 `json:"stored_fields_in_bytes"`
	DocValues   int64 `json:"doc_values_in_bytes"`
	Skipper     int64 `json:"doc_values_skipper_in_bytes"`
	Points      int64 `json:"points_in_bytes"`
	Norms       int64 `json:"norms_in_bytes"`
	TermVectors int64 `json:"term_vectors_in_bytes"`
	KNN         int64 `json:"knn_vectors_in_bytes"`
	Bloom       int64 `json:"bloom_filter_in_bytes"`
}
