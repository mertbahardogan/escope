package constants

const (
	QueueSizeField             = "queue_size"
	BreakerLimitBytesField     = "limit_size_in_bytes"
	BreakerEstimatedBytesField = "estimated_size_in_bytes"
	BreakerOverheadField       = "overhead"
	PressurePeakFlag           = "peak"
	QueueUsageMetric           = "queue-usage"
	BreakerMemoryMetric        = "breaker-memory"
	PressureWarningPercent     = 80
	PressureCriticalPercent    = 95
	PressureMetricNames        = PressureMetric + ", " + QueueUsageMetric + ", " + BreakerMemoryMetric + ", " + RejectionsMetric + " or " + BreakerTripsMetric
	PressureMetric             = "pressure"
	RejectionsMetric           = "rejections"
	BreakerTripsMetric         = "breaker-trips"
	BreakerMetric              = "breaker"
	PressureHistoryLimit       = 60
	RecordSectionPressure      = "request_pressure"
	PressureMetricsHelp        = "Select " + PressureMetricNames
	PressureSourceHelp         = "Filter by exact thread pool or circuit breaker name"
)
