package constants

import "time"

const (
	TimestampField        = "timestamp"
	JVMAtFlag             = "at"
	JVMPeak               = "peak"
	JVMLongest            = "longest"
	JVMAtHelp             = "Show hot threads and queries at each node’s CPU peak (peak), longest sampled search (longest), a chart column (1-based), local HH:MM:SS or an RFC3339 timestamp"
	UnrecognizedThreads   = "Unrecognized thread sample."
	RecordTickPrefix      = "TICK "
	SustainedCPUSamples   = 3
	RisingHeapSamples     = 3
	GCPressureWarning     = 25
	GCPressureCritical    = 50
	JVMHistoryLimit       = 60
	JVMClusterConcurrency = 3
	JVMMaxGap             = 3 * time.Minute
	JVMMaxAge             = 10 * time.Minute
)
