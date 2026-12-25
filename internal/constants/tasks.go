package constants

const (
	WebTasksPath          = "/tasks"
	TasksUnavailable      = "task capture unavailable. Check cluster monitoring permissions and connectivity"
	TasksJSON             = "json"
	TaskIDField           = "task_id"
	ParentTaskIDField     = "parent_task_id"
	ActionField           = "action"
	DescriptionField      = "description"
	RunningTimeNSField    = "running_time_ns"
	StartTimeField        = "start_time"
	TaskListAction        = "cluster:monitor/tasks/lists"
	TaskSearchAction      = "indices:data/read/search"
	TaskMultiSearchAction = "indices:data/read/msearch"
	TaskReindexAction     = "indices:data/write/reindex"
	TaskBulkAction        = "indices:data/write/bulk"
	TaskQueriesFlag       = "queries"
	TaskRequestPrefix     = "requests["
	TaskAllIndices        = "All indices"
	TaskNodeStats         = "cluster:monitor/nodes/stats"
	TaskNodeInfo          = "cluster:monitor/nodes/info"
	TaskIndexStats        = "indices:monitor/stats"
	TaskQueryAction       = "indices:data/read/esql"
	TaskHealthAction      = "health-node[c]"
	TaskPersistent        = "persistent"
	TaskMonitor           = ":monitor/"
	TaskShardPrefix       = "shardId[["
	TaskSourcePrefix      = "source["
	TaskSearch            = "Search"
	TaskBackground        = "Background"
	TaskWrite             = "Indexing"
	TaskOther             = "Other"
	TaskWritePrefix       = "indices:data/write/"
	TaskQueryPhase        = "phase/query"
	TaskFetchPhase        = "phase/fetch"
	TaskMissingQuery      = "Query details unavailable"
	TaskClauseSeparator   = "  /  "
	TaskMaxQueries        = 20
	TaskIDDepth           = 16
	TaskSummaryLimit      = 180
	TaskMaxClauses        = 6
	TaskMaxDepth          = 8
	TaskFingerprintBytes  = 5
	TaskUnknownTime       = -1
	QueryField            = "query"
	QueryBool             = "bool"
	QueryFilter           = "filter"
	QueryMust             = "must"
	QueryShould           = "should"
	QueryMustNot          = "must_not"
	QueryKNN              = "knn"
	QueryMultiMatch       = "multi_match"
	QueryMatchAll         = "match_all"
	QueryScript           = "script"
	QueryNested           = "nested"
	QueryBoost            = "boost"
	QueryName             = "_name"
	PathField             = "path"
	QueryMeta             = "meta"
	QueryExists           = "exists"
	QueryString           = "query_string"
	QuerySimpleString     = "simple_query_string"
	QueryConstantScore    = "constant_score"
	QueryFunctionScore    = "function_score"
	QueryScriptScore      = "script_score"
	QueryPostFilter       = "post_filter"
	QueryRetriever        = "retriever"
	QueryValue            = "value"
	QuerySize             = "size"
	QuerySort             = "sort"
	QueryAggs             = "aggs"
	QueryAggregations     = "aggregations"
)

const (
	RecurringQueriesMetric = "recurring-queries"
	QueryMinCPUFlag        = "min-cpu"
	QueryMinCPUHelp        = "Minimum node CPU percentage for recurring queries (0 to 100)"
	QueryMinCPUError       = "--min-cpu must be between 0 and 100"
	QueryHistorySamples    = 6
	QueryRepeatMinimum     = 2
	WebQueryHistoryBytes   = 8 << 20
)

const (
	QueryGroupFlag      = "group-by"
	QueryExact          = "exact"
	QueryPattern        = "pattern"
	QueryGroupHelp      = "Group by exact request body (exact) or query structure ignoring search values and filters (pattern)"
	QueryGroupError     = "--group-by must be exact or pattern"
	QueryOrder          = "order"
	QueryDefaultField   = "default_field"
	QueryDisMax         = "dis_max"
	QueryAsc            = "asc"
	QueryDesc           = "desc"
	QueryStandard       = "standard"
	QueryCombinedFields = "combined_fields"
	QueryScore          = "_score"
	QueryPatternVersion = "pattern-v1"
)
