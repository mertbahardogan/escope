package constants

const (
	WebThreadFormat         = "format"
	WebThreadSummary        = "summary"
	WebHotThreadsNode       = "node"
	TypeField               = "type"
	HotThreadsWait          = "wait"
	HotThreadsBlock         = "block"
	WebAllNodes             = "_all"
	WebLocalNode            = "_local"
	WebMasterNode           = "_master"
	WebNodeIDPattern        = "^[a-zA-Z0-9_-]+$"
	WebHotThreadsPath       = "/hot-threads"
	HotThreadsUnavailable   = "Hot threads are unavailable. Check node availability, monitoring permissions and support for this measurement."
	SlowQueryMillis         = 50
	SlowIndexMillis         = 100
	SizeInBytesField        = "size_in_bytes"
	JVMUptimeField          = "uptime_in_millis"
	WebPort                 = 8080
	WebHost                 = "127.0.0.1"
	WebHeaderTimeoutSeconds = 5
	WebIdleTimeoutSeconds   = 60
	WebShutdownSeconds      = 5
	WebBindFlag             = "bind"
	WebInvalidBind          = "bind must be a local loopback or private IP address"
	WebNetworkWarning       = "HTTP is unencrypted. Anyone who can reach this address can view data and use all management tools. Only use a trusted network."
	WebPortFlag             = "port"
	WebClusterPath          = "/api/clusters"
	WebDirectHost           = "Direct connection"
	WebStartFormat          = "Open http://%s in your browser. Press Ctrl+C to stop.\n"
	WebBadHost              = "invalid Elasticsearch address"
	ClusterUnavailable      = "cluster health is unavailable. Check connectivity and monitoring permissions"
	WebTimeout              = "Cluster request timed out. Check connectivity or increase the escope config timeout."
	MissingMetrics          = "missing Elasticsearch metrics"
	LoadAverageField        = "load_average"
	LoadMinuteField         = "1m"
	MaxInBytesField         = "max_in_bytes"
)

const (
	ThreadPoolField           = "thread_pool"
	QueueField                = "queue"
	RejectedField             = "rejected"
	BreakersField             = "breakers"
	TrippedField              = "tripped"
	AdjustedTotalInBytesField = "adjusted_total_in_bytes"
	FreeInBytesField          = "free_in_bytes"
	CgroupField               = "cgroup"
	MemoryField               = "memory"
	LimitInBytesField         = "limit_in_bytes"
	IOStatsField              = "io_stats"
	ReadKilobytesField        = "read_kilobytes"
	ReadOperationsField       = "read_operations"
	DenseVectorField          = "dense_vector"
	ValueCountField           = "value_count"
	OffHeapField              = "off_heap"
	TotalSizeBytesField       = "total_size_bytes"
	VectorGraphBytesField     = "total_vex_size_bytes"
	VectorDataBytesField      = "total_vec_size_bytes"
	VectorQuantizedBytesField = "total_veq_size_bytes"
	VectorBinaryBytesField    = "total_veb_size_bytes"
	QueryCacheField           = "query_cache"
	RequestCacheField         = "request_cache"
	FieldDataField            = "fielddata"
	MemorySizeInBytesField    = "memory_size_in_bytes"
	EvictionsField            = "evictions"
	HitCountField             = "hit_count"
	MissCountField            = "miss_count"
)

const (
	WebRequestBytes       = 128 << 10
	WebCacheForecastBytes = 512 << 10
	WebMaxDataNodes       = 1000
	WebMaxCopies          = 4096
	WebMaxReplicas        = 100
	WebMaxSize            = 90000000
	WebMaxQuantity        = 1e15
	WebMaxTimeout         = 3600
	WebToolRoute          = "POST /api/tools/{action}"
	WebCatalogHeader      = "X-Escope-Catalog"
	WebStaleCatalog       = "Connections have changed. Reload the dashboard."
	WebInvalidInput       = "check the selected cluster and input values"
	WebInvalidPlan        = "use non-negative numbers, up to 1,000 nodes, 100 replicas per shard and 4,096 shard copies"
	WebToolFailure        = "Request failed. Check the selection, connection and Elasticsearch permissions."
	WebConfigFailure      = "cannot update connections. Check the alias, host, credentials and config file"
	WebRecordFailure      = "recording unavailable. Check the running session, interval and Desktop permissions"
)
