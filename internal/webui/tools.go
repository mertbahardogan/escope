package webui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mertbahardogan/escope/internal/calculator"
	"github.com/mertbahardogan/escope/internal/calculatorsession"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/monitor"
	"github.com/mertbahardogan/escope/internal/services"
)

type Access struct {
	Reload         func(config.HostConfig) []Cluster
	StartRecording func(alias, host string, interval int) error
}

type toolServer struct {
	access  Access
	catalog atomic.Pointer[catalog]
	mu      sync.Mutex
	timeout atomic.Int64
}

type toolRequest struct {
	GroupBy                                             string
	QueryHistory                                        monitor.JVMHistory
	MinCPU                                              *int
	Cluster                                             int
	Window                                              *monitor.CacheWindow
	ReserveGiB                                          *float64
	Index, Field, Value, Document, Analyzer, Mode, Text string
	Nested                                              bool
	Fields                                              []string
	Alias, DisplayName, Host, Username, Password        string
	Secure                                              bool
	Seconds                                             int
	Size                                                int
	Log                                                 string
	Confirm                                             bool
}

const (
	defaults         = "defaults"
	calculate        = "calculate"
	savePlan         = "save-plan"
	clearPlan        = "clear-plan"
	seedPlan         = "seed-plan"
	indexPlan        = "index-plan"
	vectorCache      = "vector-cache"
	cacheForecast    = "cache-forecast"
	pressureForecast = "pressure-forecast"
	session          = "session"
	setIndex         = "set-index"
	mapping          = "mapping"
	settings         = "settings"
	exists           = "exists"
	cardinality      = "cardinality"
	vectors          = "vectors"
	ping             = "ping"
	analyze          = "analyze"
	diskUsage        = "disk-usage"
	docValues        = "docvalues"
	incidentGet      = "incident-settings"
	incidentApply    = "incident-apply"
)

var (
	errInvalid     = errors.New(constants.WebInvalidInput)
	errInvalidPlan = errors.New(constants.WebInvalidPlan)
)

func (s *toolServer) serve(w http.ResponseWriter, r *http.Request) {
	list := s.current(w, r)
	if list == nil {
		return
	}
	action := r.PathValue("action")
	var input toolRequest
	maxBytes := int64(constants.WebRequestBytes)
	switch action {
	case constants.RecurringQueriesMetric:
		maxBytes = constants.WebQueryHistoryBytes
	case cacheForecast, pressureForecast:
		maxBytes = constants.WebCacheForecastBytes
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	decoder.DisallowUnknownFields()
	if r.Header.Get("Content-Type") != "application/json" || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, constants.WebInvalidInput, http.StatusBadRequest)
		return
	}
	limit := time.Duration(s.timeout.Load())
	if action == diskUsage {
		limit = max(limit, constants.DiskUsageTimeoutSeconds*time.Second)
	}
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	result, err := s.run(ctx, list, action, input)
	if err == nil {
		writeJSON(w, result)
		return
	}
	var badPlan planError
	switch {
	case err == errInvalid, err == errInvalidPlan, errors.As(err, &badPlan):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err == errConfigFailure, err == errRecordFailure:
		http.Error(w, err.Error(), http.StatusBadGateway)
	default:
		http.Error(w, constants.WebToolFailure, http.StatusBadGateway)
	}
}

func validPart(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\%?#\r\n\x00")
}

func validIndex(name string) bool {
	return validPart(name) && !strings.ContainsAny(name, "*,: ") && !strings.HasPrefix(name, "_")
}

type docValuesResult struct {
	*services.DocValueSample
	Endpoint string `json:"endpoint,omitempty"`
}

func credentialFreeEndpoint(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	clean := &url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   strings.TrimRight(u.Path, "/"),
	}
	return clean.String()
}

func (s *toolServer) run(ctx context.Context, list *catalog, action string, q toolRequest) (any, error) {
	if action == defaults {
		return calculator.DefaultFields(), nil
	}
	if action == calculate {
		return plan(q.Fields)
	}
	switch action {
	case applyHosts, hosts, saveHost, deleteHost, clearHosts, activeHost, timeout:
		return s.manage(action, Cluster{}, q)
	}
	if q.Cluster < 0 || q.Cluster >= len(list.clusters) {
		return nil, errInvalid
	}
	c := list.clusters[q.Cluster]
	switch action {
	case constants.RecurringQueriesMetric:
		return recurringReport(q)
	case cacheForecast, pressureForecast:
		return forecastReport(action, q)
	case session, setIndex, savePlan, clearPlan:
		s.mu.Lock()
		defer s.mu.Unlock()
		return hostSession(action, c.Host, q)
	case recording, start, stop, logTail:
		return s.manage(action, c, q)
	}
	if c.Client == nil {
		return nil, errInvalid
	}
	if action == ping {
		return monitor.Ping(ctx, c.Client)
	}
	res, err := runClusterTool(ctx, elastic.NewClientWrapper(c.Client), action, q)
	if err != nil || action != docValues {
		return res, err
	}
	sample, ok := res.(*services.DocValueSample)
	if !ok {
		return res, nil
	}
	return docValuesResult{DocValueSample: sample, Endpoint: credentialFreeEndpoint(c.Host)}, nil
}

func runClusterTool(ctx context.Context, client interfaces.ElasticClient, action string, q toolRequest) (any, error) {
	if action == analyze {
		return analyzeText(ctx, client, q)
	}
	if action == vectorCache || action == indexPlan || action == seedPlan {
		return runSizingTool(ctx, client, action, q)
	}
	if !validIndex(q.Index) {
		return nil, errInvalid
	}
	return runIndexTool(ctx, client, action, q)
}

func runSizingTool(ctx context.Context, client interfaces.ElasticClient, action string, q toolRequest) (any, error) {
	if action == seedPlan && q.Index == "" {
		stats, err := services.NewClusterService(client).GetClusterStats(ctx)
		if err != nil {
			return nil, err
		}
		return calculator.FromStats(stats).Fields(), nil
	}
	if q.ReserveGiB != nil && (*q.ReserveGiB < 0 || *q.ReserveGiB > constants.WebMaxQuantity) {
		return nil, errInvalid
	}
	if action == vectorCache {
		return monitor.LoadVectorCache(ctx, client, q.ReserveGiB)
	}
	if !validIndex(q.Index) {
		return nil, errInvalid
	}
	sizing, err := monitor.LoadIndexSizing(ctx, client, q.Index, q.Field, q.ReserveGiB)
	if err != nil {
		return nil, err
	}
	if action == seedPlan {
		return sizing.Fields, nil
	}
	return sizing, nil
}

func runIndexTool(ctx context.Context, client interfaces.ElasticClient, action string, q toolRequest) (any, error) {
	index := services.NewIndexService(client)
	switch action {
	case diskUsage:
		if !q.Confirm {
			return nil, errInvalid
		}
		return index.GetDiskUsage(ctx, q.Index)
	case mapping:
		return index.GetIndexMapping(ctx, q.Index)
	case settings:
		return index.GetIndexSettings(ctx, q.Index)
	case exists, cardinality:
		if strings.TrimSpace(q.Field) == "" || (q.Nested && !strings.Contains(q.Field, ".")) {
			return nil, errInvalid
		}
		if action == exists {
			return index.CountDocumentsByFieldQuery(ctx, q.Index, q.Field, q.Value, q.Nested)
		}
		return index.FieldValueCardinality(ctx, q.Index, q.Field, q.Nested)
	case vectors:
		if !validPart(q.Document) {
			return nil, errInvalid
		}
		return services.NewTermvectorsService(client).GetDocumentTermvectors(ctx, q.Index, q.Document, q.Fields)
	case docValues:
		return services.InspectDocValues(ctx, client, q.Index, q.Fields, q.Size)
	case incidentGet:
		return services.GetIncidentSettings(ctx, client, q.Index)
	case incidentApply:
		if !q.Confirm {
			return nil, errInvalid
		}
		if _, err := services.ValidateIncidentSetting(q.Field, q.Value); err != nil {
			return nil, errInvalid
		}
		return services.ApplyIncidentSetting(ctx, client, q.Index, q.Field, q.Value, q.Fields)
	}
	return nil, errInvalid
}

type planError string

func (e planError) Error() string { return string(e) }

func plan(fields []string) (any, error) {
	in, msg := calculator.ParseFields(fields)
	if msg != "" {
		return nil, planError(msg)
	}
	for _, f := range fields {
		n, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(n) || n < 0 || n > constants.WebMaxQuantity {
			return nil, errInvalidPlan
		}
	}
	if in.DataNodes > constants.WebMaxDataNodes || in.DedicatedMasters > constants.WebMaxDataNodes || in.Shards > constants.WebMaxCopies || in.ReplicasPerShard > constants.WebMaxReplicas || in.Shards*(1+in.ReplicasPerShard) > constants.WebMaxCopies || in.GBSize > constants.WebMaxSize {
		return nil, errInvalidPlan
	}
	result := calculator.Compute(in)
	rows := calculator.NodeSummaries(in, result.Allocation)
	return struct {
		Result    calculator.Result
		Nodes     []calculator.NodeSummary
		Resources []calculator.NodeResourceView
	}{result, rows, calculator.NodeResourceViews(in, rows)}, nil
}

func hostSession(action, host string, q toolRequest) (config.HostSessionData, error) {
	var state config.HostSessionData
	if !config.ValidHost(host) {
		return state, errInvalid
	}
	cfg, err := config.Load()
	if err != nil {
		return state, errConfigFailure
	}
	key := config.CanonicalSessionHostKey(host)
	state = config.PickMergedHostSession(cfg, key, host)
	switch action {
	case session:
		if state.Calculator != nil {
			state.Calculator.Fields = calculatorsession.MigrateFields(state.Calculator.Fields)
		}
		return state, nil
	case setIndex:
		if q.Index != "" && !validIndex(q.Index) {
			return state, errInvalid
		}
		state.DefaultIndex = q.Index
	case savePlan:
		if _, err := plan(q.Fields); err != nil {
			return state, err
		}
		state.Calculator = &config.CalculatorSession{Fields: q.Fields}
	case clearPlan:
		state.Calculator = nil
	}
	config.PruneDuplicateSessionKeys(&cfg, key, host)
	if state.DefaultIndex == "" && state.Calculator == nil {
		delete(cfg.Sessions, key)
	} else {
		cfg.Sessions[key] = state
	}
	return state, config.Save(cfg)
}

func recurringReport(q toolRequest) (any, error) {
	if q.MinCPU == nil || *q.MinCPU < 0 || *q.MinCPU > constants.HundredMultiplier || len(q.QueryHistory) > constants.JVMHistoryLimit {
		return nil, errInvalid
	}
	var last int64
	for _, sample := range q.QueryHistory {
		if sample.At <= last || len(sample.Nodes) > constants.WebMaxDataNodes {
			return nil, errInvalid
		}
		last = sample.At
		seen := make(map[string]bool)
		for _, n := range sample.Nodes {
			if seen[n.NodeID] || !nodeIDPattern.MatchString(n.NodeID) || n.CPU == nil || *n.CPU < 0 || *n.CPU > constants.HundredMultiplier || n.Queries != nil && len(n.Queries.Rows) > constants.TaskMaxQueries {
				return nil, errInvalid
			}
			seen[n.NodeID] = true
		}
	}
	if q.GroupBy == "" {
		q.GroupBy = constants.QueryExact
	}
	if monitor.ValidateQueryGroup(q.GroupBy) != nil {
		return nil, errInvalid
	}
	return q.QueryHistory.GroupQueries(*q.MinCPU, q.GroupBy), nil
}

func forecastReport(action string, q toolRequest) (any, error) {
	if q.Window == nil || len(q.Window.Times) == 0 || len(q.Window.Times) > constants.CacheForecastWindow || len(q.Window.Values) > constants.WebMaxDataNodes {
		return nil, errInvalid
	}
	for id, values := range q.Window.Values {
		if !nodeIDPattern.MatchString(id) || len(values) != len(q.Window.Times) {
			return nil, errInvalid
		}
	}
	if action == pressureForecast {
		return q.Window.PressureForecast(), nil
	}
	return q.Window.Forecast(), nil
}

func analyzeText(ctx context.Context, client interfaces.ElasticClient, q toolRequest) (any, error) {
	if q.Text == "" || q.Analyzer == "" || (q.Index != "" && !validIndex(q.Index)) {
		return nil, errInvalid
	}
	switch q.Mode {
	case constants.AnalyzerField, constants.TokenizerField:
	case constants.AnalyzeField, constants.NormalizerField:
		if q.Index == "" {
			return nil, errInvalid
		}
	default:
		return nil, errInvalid
	}
	return services.NewAnalyzeService(client).AnalyzeText(ctx, q.Index, q.Analyzer, q.Text, q.Mode)
}
