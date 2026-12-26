package prometheus

import (
	"bytes"
	"fmt"
	"io"
	"runtime/metrics"
	"sync"

	"github.com/andrepxx/location-visualizer/auth/session"
)

/*
 * Global constants.
 */
const (
	TYPE_GAUGE = "gauge"
)

/*
 * Collects metrics from the Go runtime.
 */
type runtimeCollectorStruct struct {
	mu      sync.Mutex
	samples []metrics.Sample
}

/*
 * Data structure representing statistics from the Go runtime.
 */
type runtimeStatisticsStruct struct {
	goRoutines       uint64
	heapAllocBytes   uint64
	memoryInuseBytes uint64
	stackInuseBytes  uint64
	sysBytes         uint64
}

/*
 * Data structure representing statistics about sessions.
 */
type sessionStatisticsStruct struct {
	active   uint64
	expired  uint64
	resident uint64
}

/*
 * Statistics about sessions.
 */
type SessionStatistics interface {
	Active() uint64
	Expired() uint64
	Resident() uint64
}

/*
 * Data structure representing Prometheus statistics.
 */
type statisticsStruct struct {
	runtime runtimeStatisticsStruct
	session sessionStatisticsStruct
}

/*
 * Statistics to be exposed via Prometheus.
 */
type Statistics interface {
	Serialize() io.Reader
	Session() SessionStatistics
}

/*
 * Data structure representing a statistics gatherer.
 */
type gathererStruct struct {
	runtimeCollector *runtimeCollectorStruct
	sessionManager   session.Manager
}

/*
 * A statistics gatherer.
 */
type Gatherer interface {
	Gather() Statistics
}

/*
 * Returns the number of active sessions.
 */
func (this *sessionStatisticsStruct) Active() uint64 {
	result := this.active
	return result
}

/*
 * Returns the number of expired sessions.
 */
func (this *sessionStatisticsStruct) Expired() uint64 {
	result := this.expired
	return result
}

/*
 * Returns the number of resident sessions.
 */
func (this *sessionStatisticsStruct) Resident() uint64 {
	result := this.resident
	return result
}

/*
 * Write a variable declaration in Prometheus format to target.
 */
func (this *statisticsStruct) declareVariable(target io.Writer, variableName string, valueType string, description string) {
	fmt.Fprintf(target, "# HELP %s %s\n", variableName, description)
	fmt.Fprintf(target, "# TYPE %s %s\n", variableName, valueType)
}

/*
 * Write a uint64 variable in Prometheus format to target.
 */
func (this *statisticsStruct) writeUint64(target io.Writer, variableName string, description string, value uint64) {
	this.declareVariable(target, variableName, TYPE_GAUGE, description)
	fmt.Fprintf(target, "%s %d\n\n", variableName, value)
}

/*
 * Serialize statistics into Prometheus format.
 */
func (this *statisticsStruct) Serialize() io.Reader {
	target := &bytes.Buffer{}

	// Session statistics.
	sessionStats := this.Session()
	activeSessions := sessionStats.Active()
	expiredSessions := sessionStats.Expired()
	residentSessions := sessionStats.Resident()
	this.writeUint64(target, "app_sessions_active", "Number of active sessions", activeSessions)
	this.writeUint64(target, "app_sessions_expired", "Number of expired sessions still resident", expiredSessions)
	this.writeUint64(target, "app_sessions_resident", "Number of resident sessions (active or expired)", residentSessions)

	// TODO: Runtime statistics.
	runtimeStats := this.runtime
	runtimeStatsGoRoutines := runtimeStats.goRoutines
	runtimeStatsHeapAllocBytes := runtimeStats.heapAllocBytes
	runtimeStatsMemoryInuseBytes := runtimeStats.memoryInuseBytes
	runtimeStatsStackInuseBytes := runtimeStats.stackInuseBytes
	runtimeStatsSysBytes := runtimeStats.sysBytes
	this.writeUint64(target, "runtime_goroutines", "Number of go routines", runtimeStatsGoRoutines)
	this.writeUint64(target, "runtime_heapalloc_bytes", "Number of bytes allocated from the heap", runtimeStatsHeapAllocBytes)
	this.writeUint64(target, "runtime_memory_inuse_bytes", "Amount of memory in use in bytes", runtimeStatsMemoryInuseBytes)
	this.writeUint64(target, "runtime_stack_inuse_bytes", "Amount of stack memory in use in bytes", runtimeStatsStackInuseBytes)
	this.writeUint64(target, "runtime_sys_bytes", "Amount of allocated system memory in bytes", runtimeStatsSysBytes)

	// Finalize result.
	buf := target.Bytes()
	fd := bytes.NewReader(buf)
	return fd
}

/*
 * Returns session statistics.
 */
func (this *statisticsStruct) Session() SessionStatistics {
	sessionStats := &this.session
	return sessionStats
}

/*
 * Gather statistics for Prometheus.
 */
func (this *gathererStruct) Gather() Statistics {
	// Runtime statistics.
	runtimeCollector := this.runtimeCollector
	samples := runtimeCollector.samples
	metrics.Read(samples)
	valTotalSys := samples[3].Value.Uint64()
	valHeapReleased := samples[2].Value.Uint64()
	valGoRoutines := samples[4].Value.Uint64()
	valHeapAllocBytes := samples[0].Value.Uint64()
	valMemoryInuseBytes := valTotalSys - valHeapReleased
	valStackInuseBytes := samples[1].Value.Uint64()
	valSysBytes := samples[3].Value.Uint64()

	/*
	 * Create runtime statistics.
	 */
	runtimeStats := runtimeStatisticsStruct{
		goRoutines:       valGoRoutines,
		heapAllocBytes:   valHeapAllocBytes,
		memoryInuseBytes: valMemoryInuseBytes,
		stackInuseBytes:  valStackInuseBytes,
		sysBytes:         valSysBytes,
	}

	// Session statistics.
	sessionManager := this.sessionManager
	sessionStatsSource := sessionManager.Statistics()
	sessionsActive := sessionStatsSource.Active()
	sessionsExpired := sessionStatsSource.Expired()
	sessionsResident := sessionStatsSource.Resident()

	/*
	 * Create session statistics.
	 */
	sessionStats := sessionStatisticsStruct{
		active:   sessionsActive,
		expired:  sessionsExpired,
		resident: sessionsResident,
	}

	/*
	 * Create statistics.
	 */
	stats := statisticsStruct{
		runtime: runtimeStats,
		session: sessionStats,
	}

	return &stats
}

/*
 * Creates a runtime metrics collector.
 */
func createRuntimeCollector() *runtimeCollectorStruct {

	/*
	 * Runtime metrics collector.
	 */
	collector := runtimeCollectorStruct{
		samples: []metrics.Sample{
			{
				// 0: HeapAlloc
				Name: "/memory/classes/heap/objects:bytes",
			},
			{
				// 1: StackInuse
				Name: "/memory/classes/heap/stacks:bytes",
			},
			{
				// 2: HeapReleased
				Name: "/memory/classes/heap/released:bytes",
			},
			{
				// 3: Sys
				Name: "/memory/classes/total:bytes",
			},
			{
				// 4: NumGoroutine
				Name: "/sched/goroutines:goroutines",
			},
		},
	}

	return &collector
}

/*
 * Creates a gatherer for Prometheus statistics.
 */
func CreateGatherer(sm session.Manager) Gatherer {
	rc := createRuntimeCollector()

	/*
	 * A statistics gatherer.
	 */
	gatherer := gathererStruct{
		runtimeCollector: rc,
		sessionManager:   sm,
	}

	return &gatherer
}
