package constants

const (
	VectorCacheMetric      = "vector-cache"
	CacheHistoryLimit      = 60
	CacheForecastWindow    = 12
	CacheForecastRises     = 3
	CacheForecastGapFactor = 3
	MappingsField          = "mappings"
	MappingField           = "mapping"
	PropertiesField        = "properties"
	DimensionsField        = "dims"
	ElementTypeField       = "element_type"
	IndexOptionsField      = "index_options"
	ConnectionsField       = "m"
	ShardsField            = "shards"
	PrimariesField         = "primaries"
	RoutingField           = "routing"
	VectorFieldDataBytes   = "vec_size_bytes"
	VectorFieldGraphBytes  = "vex_size_bytes"
	VectorFieldScalarBytes = "veq_size_bytes"
	VectorFieldBinaryBytes = "veb_size_bytes"
	FloatElement           = "float"
	HNSWIndex              = "hnsw"
	FlatIndex              = "flat"
	Int8Encoding           = "int8"
	Int4Encoding           = "int4"
	BinaryEncoding         = "bbq"
	DiskBBQIndex           = "bbq_disk"
	CalculatorFieldFlag    = "field"
	AllIndicesFlag         = "all-indices"
	ReserveGiBFlag         = "reserve-gib"
	NodeResultsField       = "_nodes"
	FailedField            = "failed"
)
