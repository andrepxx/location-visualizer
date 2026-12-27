package prometheus

import (
	"bytes"
	"fmt"
	"io"
	"runtime/metrics"
	"sync"

	"github.com/andrepxx/location-visualizer/auth/session"
	"github.com/andrepxx/location-visualizer/geo/geodb"
	"github.com/andrepxx/location-visualizer/meta"
	"github.com/andrepxx/location-visualizer/tile/tiledb"
	"github.com/andrepxx/location-visualizer/webserver"
)

/*
 * Global constants.
 */
const (
	TYPE_COUNTER = "counter"
	TYPE_GAUGE   = "gauge"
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
 * Data structure representing statistics from the image database.
 */
type imageDatabaseStatisticsStruct struct {
	sizeBytes uint64
}

/*
 * Statistics from the image database.
 */
type ImageDatabaseStatistics interface {
	SizeBytes() uint64
}

/*
 * Data structure representing statistics from the index database.
 */
type indexDatabaseStatisticsStruct struct {
	entries   uint64
	sizeBytes uint64
}

/*
 * Statistics from the index database.
 */
type IndexDatabaseStatistics interface {
	Entries() uint64
	SizeBytes() uint64
}

/*
 * Data structure representing statistics from the location database.
 */
type locationDatabaseStatisticsStruct struct {
	entries   uint64
	sizeBytes uint64
}

/*
 * Statistics from the location database.
 */
type LocationDatabaseStatistics interface {
	Entries() uint64
	SizeBytes() uint64
}

/*
 * Data structure representing statistics from the activity database
 */
type activityDatabaseStatisticsStruct struct {
	entries uint64
}

/*
 * Statistics from the activity database.
 */
type ActivityDatabaseStatistics interface {
	Entries() uint64
}

/*
 * Data structure representing statistics about sessions.
 */
type sessionStatisticsStruct struct {
	active  uint64
	expired uint64
}

/*
 * Statistics about sessions.
 */
type SessionStatistics interface {
	Active() uint64
	Expired() uint64
}

/*
 * Statistics about the web server.
 */
type webServerStatisticsStruct struct {
	requestsInFlightAPI      uint64
	requestsInFlightFile     uint64
	requestsInFlightRedirect uint64
	requestsTotal            uint64
}

/*
 * Web server statistics.
 */
type WebServerStatistics interface {
	RequestsInFlightAPI() uint64
	RequestsInFlightFile() uint64
	RequestsInFlightRedirect() uint64
	RequestsTotal() uint64
}

/*
 * Data structure representing Prometheus statistics.
 */
type statisticsStruct struct {
	runtime          runtimeStatisticsStruct
	imageDatabase    imageDatabaseStatisticsStruct
	indexDatabase    indexDatabaseStatisticsStruct
	locationDatabase locationDatabaseStatisticsStruct
	activityDatabase activityDatabaseStatisticsStruct
	session          sessionStatisticsStruct
	webServer        webServerStatisticsStruct
}

/*
 * Statistics to be exposed via Prometheus.
 */
type Statistics interface {
	ActivityDatabase() ActivityDatabaseStatistics
	ImageDatabase() ImageDatabaseStatistics
	IndexDatabase() IndexDatabaseStatistics
	LocationDatabase() LocationDatabaseStatistics
	Serialize() io.Reader
	Session() SessionStatistics
	WebServer() WebServerStatistics
}

/*
 * Data structure representing a statistics gatherer.
 */
type gathererStruct struct {
	runtimeCollector *runtimeCollectorStruct
	imageDatabase    tiledb.ImageDatabase
	indexDatabase    tiledb.IndexDatabase
	locationDatabase geodb.Database
	activityDatabase meta.Activities
	sessionManager   session.Manager
	webServer        webserver.WebServer
}

/*
 * A statistics gatherer.
 */
type Gatherer interface {
	Gather() Statistics
}

/*
 * Returns the size of the image database in bytes.
 */
func (this *imageDatabaseStatisticsStruct) SizeBytes() uint64 {
	result := this.sizeBytes
	return result
}

/*
 * Returns the number of entries in the index database.
 */
func (this *indexDatabaseStatisticsStruct) Entries() uint64 {
	result := this.entries
	return result
}

/*
 * Returns the size of the index database in bytes.
 */
func (this *indexDatabaseStatisticsStruct) SizeBytes() uint64 {
	result := this.sizeBytes
	return result
}

/*
 * Returns the number of entries in the location database.
 */
func (this *locationDatabaseStatisticsStruct) Entries() uint64 {
	result := this.entries
	return result
}

/*
 * Returns the size of the location database in bytes.
 */
func (this *locationDatabaseStatisticsStruct) SizeBytes() uint64 {
	result := this.sizeBytes
	return result
}

/*
 * Returns the number of entries in the activity database.
 */
func (this *activityDatabaseStatisticsStruct) Entries() uint64 {
	result := this.entries
	return result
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
 * Returns the number of in-flight API requests.
 */
func (this *webServerStatisticsStruct) RequestsInFlightAPI() uint64 {
	result := this.requestsInFlightAPI
	return result
}

/*
 * Returns the number of in-flight static file requests.
 */
func (this *webServerStatisticsStruct) RequestsInFlightFile() uint64 {
	result := this.requestsInFlightFile
	return result
}

/*
 * Returns the number of in-flight redirect requests.
 */
func (this *webServerStatisticsStruct) RequestsInFlightRedirect() uint64 {
	result := this.requestsInFlightRedirect
	return result
}

/*
 * Returns the number of total requests processed by the server.
 */
func (this *webServerStatisticsStruct) RequestsTotal() uint64 {
	result := this.requestsTotal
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
func (this *statisticsStruct) writeUint64(target io.Writer, variableName string, valueType string, description string, value uint64) {
	this.declareVariable(target, variableName, valueType, description)
	fmt.Fprintf(target, "%s %d\n\n", variableName, value)
}

/*
 * Write a variable with multiple subtypes and uint64 values in Prometheus format to target.
 */
func (this *statisticsStruct) writeUints64(target io.Writer, variableName string, category string, subTypes []string, valueType string, description string, values []uint64) {
	this.declareVariable(target, variableName, valueType, description)

	/*
	 * Iterate over all subtypes.
	 */
	for i, subType := range subTypes {
		value := values[i]
		fmt.Fprintf(target, "%s{%s=\"%s\"} %d\n", variableName, category, subType, value)
	}

	fmt.Fprint(target, "\n")
}

/*
 * Returns activity database statistics.
 */
func (this *statisticsStruct) ActivityDatabase() ActivityDatabaseStatistics {
	result := this.activityDatabase
	return &result
}

/*
 * Returns image database statistics.
 */
func (this *statisticsStruct) ImageDatabase() ImageDatabaseStatistics {
	result := this.imageDatabase
	return &result
}

/*
 * Returns index database statistics.
 */
func (this *statisticsStruct) IndexDatabase() IndexDatabaseStatistics {
	result := this.indexDatabase
	return &result
}

/*
 * Returns location database statistics.
 */
func (this *statisticsStruct) LocationDatabase() LocationDatabaseStatistics {
	result := this.locationDatabase
	return &result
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

	subTypesSessions := []string{
		"active",
		"expired",
	}

	valuesSessions := []uint64{
		activeSessions,
		expiredSessions,
	}

	this.writeUints64(target, "locviz_sessions", "state", subTypesSessions, TYPE_GAUGE, "Number of sessions tracked by the app", valuesSessions)

	// Image database statistics
	imageDbStats := this.ImageDatabase()
	imageDbSizeBytes := imageDbStats.SizeBytes()
	this.writeUint64(target, "locviz_tile_imagedb_size_bytes", TYPE_GAUGE, "Size of tile image database in bytes", imageDbSizeBytes)

	// Index database statistics
	indexDbStats := this.IndexDatabase()
	indexDbEntries := indexDbStats.Entries()
	indexDbSizeBytes := indexDbStats.SizeBytes()
	this.writeUint64(target, "locviz_tile_indexdb_entries", TYPE_GAUGE, "Number of entries in tile index database", indexDbEntries)
	this.writeUint64(target, "locviz_tile_indexdb_size_bytes", TYPE_GAUGE, "Size of tile index database in bytes", indexDbSizeBytes)

	// Location database statistics
	locationDbStats := this.LocationDatabase()
	locationDbEntries := locationDbStats.Entries()
	locationDbSizeBytes := locationDbStats.SizeBytes()
	this.writeUint64(target, "locviz_geodb_entries", TYPE_GAUGE, "Number of entries in location database", locationDbEntries)
	this.writeUint64(target, "locviz_geodb_size_bytes", TYPE_GAUGE, "Size of location database in bytes", locationDbSizeBytes)

	// Activity database statistics
	activityDbStats := this.ActivityDatabase()
	activityDbEntries := activityDbStats.Entries()
	this.writeUint64(target, "locviz_activitydb_entries", TYPE_GAUGE, "Number of entries in activity database", activityDbEntries)

	// Webserver statistics
	webServerStats := this.WebServer()
	requestsInFlightAPI := webServerStats.RequestsInFlightAPI()
	requestsInFlightFile := webServerStats.RequestsInFlightFile()
	requestsInFlightRedirect := webServerStats.RequestsInFlightRedirect()
	requestsTotal := webServerStats.RequestsTotal()

	subTypesInFlight := []string{
		"api",
		"file",
		"redirect",
	}

	valuesInFlight := []uint64{
		requestsInFlightAPI,
		requestsInFlightFile,
		requestsInFlightRedirect,
	}

	this.writeUints64(target, "locviz_requests_inflight", "type", subTypesInFlight, TYPE_GAUGE, "Number of in-flight requests", valuesInFlight)
	this.writeUint64(target, "locviz_requests_total", TYPE_COUNTER, "Number of total requests", requestsTotal)

	// Runtime statistics.
	runtimeStats := this.runtime
	runtimeStatsGoRoutines := runtimeStats.goRoutines
	runtimeStatsHeapAllocBytes := runtimeStats.heapAllocBytes
	runtimeStatsMemoryInuseBytes := runtimeStats.memoryInuseBytes
	runtimeStatsStackInuseBytes := runtimeStats.stackInuseBytes
	runtimeStatsSysBytes := runtimeStats.sysBytes
	this.writeUint64(target, "go_goroutines", TYPE_GAUGE, "Number of go routines", runtimeStatsGoRoutines)
	this.writeUint64(target, "go_memstats_heap_alloc_bytes", TYPE_GAUGE, "Number of bytes allocated from the heap", runtimeStatsHeapAllocBytes)
	this.writeUint64(target, "go_memstats_stack_inuse_bytes", TYPE_GAUGE, "Amount of stack memory in use in bytes", runtimeStatsStackInuseBytes)
	this.writeUint64(target, "go_memory_inuse_bytes", TYPE_GAUGE, "Amount of memory in use in bytes", runtimeStatsMemoryInuseBytes)
	this.writeUint64(target, "go_memstats_sys_bytes", TYPE_GAUGE, "Amount of allocated system memory in bytes", runtimeStatsSysBytes)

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
 * Returns web server statistics.
 */
func (this *statisticsStruct) WebServer() WebServerStatistics {
	webServerStats := &this.webServer
	return webServerStats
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

	/*
	 * Create session statistics.
	 */
	sessionStats := sessionStatisticsStruct{
		active:  sessionsActive,
		expired: sessionsExpired,
	}

	// Image database statistics.
	imageDatabase := this.imageDatabase
	imageDatabaseSizeBytes, _ := imageDatabase.Size()

	/*
	 * Create image database statistics.
	 */
	imageDatabaseStats := imageDatabaseStatisticsStruct{
		sizeBytes: imageDatabaseSizeBytes,
	}

	// Index database statistics.
	indexDatabase := this.indexDatabase
	indexDatabaseEntries, _ := indexDatabase.Length()
	indexDatabaseSizeBytes, _ := indexDatabase.Size()

	/*
	 * Create index database statistics.
	 */
	indexDatabaseStats := indexDatabaseStatisticsStruct{
		entries:   indexDatabaseEntries,
		sizeBytes: indexDatabaseSizeBytes,
	}

	// Location database statistics.
	locationDatabase := this.locationDatabase
	locationDatabaseEntries, _ := locationDatabase.LocationCount()
	locationDatabaseEntries64 := uint64(locationDatabaseEntries)
	locationDatabaseSizeBytes, _ := locationDatabase.Size()

	/*
	 * Create location database statistics.
	 */
	locationDatabaseStats := locationDatabaseStatisticsStruct{
		entries:   locationDatabaseEntries64,
		sizeBytes: locationDatabaseSizeBytes,
	}

	// Activity database statistics.
	activityDatabase := this.activityDatabase
	activityDatabaseEntries := activityDatabase.Length()
	activityDatabaseEntries64 := uint64(activityDatabaseEntries)

	/*
	 * Create activity database statistics.
	 */
	activityDatabaseStats := activityDatabaseStatisticsStruct{
		entries: activityDatabaseEntries64,
	}

	// Web server statistics.
	webServer := this.webServer
	webServerStatsSource := webServer.Statistics()
	inFlightAPI := webServerStatsSource.RequestsInFlightAPI()
	inFlightFile := webServerStatsSource.RequestsInFlightFile()
	inFlightRedirect := webServerStatsSource.RequestsInFlightRedirect()
	rqTotal := webServerStatsSource.RequestsTotal()

	/*
	 * Create web server statitics.
	 */
	webServerStats := webServerStatisticsStruct{
		requestsInFlightAPI:      inFlightAPI,
		requestsInFlightFile:     inFlightFile,
		requestsInFlightRedirect: inFlightRedirect,
		requestsTotal:            rqTotal,
	}

	/*
	 * Create statistics.
	 */
	stats := statisticsStruct{
		imageDatabase:    imageDatabaseStats,
		indexDatabase:    indexDatabaseStats,
		locationDatabase: locationDatabaseStats,
		activityDatabase: activityDatabaseStats,
		runtime:          runtimeStats,
		session:          sessionStats,
		webServer:        webServerStats,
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
func CreateGatherer(sm session.Manager, idxdb tiledb.IndexDatabase, imgdb tiledb.ImageDatabase, locationdb geodb.Database, activitydb meta.Activities, srv webserver.WebServer) Gatherer {
	rc := createRuntimeCollector()

	/*
	 * A statistics gatherer.
	 */
	gatherer := gathererStruct{
		runtimeCollector: rc,
		imageDatabase:    imgdb,
		indexDatabase:    idxdb,
		locationDatabase: locationdb,
		activityDatabase: activitydb,
		sessionManager:   sm,
		webServer:        srv,
	}

	return &gatherer
}
