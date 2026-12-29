package controller

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/andrepxx/location-visualizer/auth/rand"
	"github.com/andrepxx/location-visualizer/auth/session"
	"github.com/andrepxx/location-visualizer/auth/user"
	"github.com/andrepxx/location-visualizer/controller/client"
	"github.com/andrepxx/location-visualizer/controller/communication"
	"github.com/andrepxx/location-visualizer/filter"
	"github.com/andrepxx/location-visualizer/geo"
	"github.com/andrepxx/location-visualizer/geo/geocsv"
	"github.com/andrepxx/location-visualizer/geo/geodb"
	"github.com/andrepxx/location-visualizer/geo/geojson"
	"github.com/andrepxx/location-visualizer/geo/geoutil"
	"github.com/andrepxx/location-visualizer/geo/gpx"
	"github.com/andrepxx/location-visualizer/geo/opengeodb"
	"github.com/andrepxx/location-visualizer/live"
	lmath "github.com/andrepxx/location-visualizer/math"
	"github.com/andrepxx/location-visualizer/meta"
	"github.com/andrepxx/location-visualizer/prometheus"
	lsync "github.com/andrepxx/location-visualizer/sync"
	"github.com/andrepxx/location-visualizer/tile"
	"github.com/andrepxx/location-visualizer/tile/tiledb"
	"github.com/andrepxx/location-visualizer/tile/tileserver"
	"github.com/andrepxx/location-visualizer/tile/tileutil"
	"github.com/andrepxx/location-visualizer/webserver"
	"github.com/andrepxx/sydney/color"
	"github.com/andrepxx/sydney/coordinates"
	"github.com/andrepxx/sydney/projection"
	"github.com/andrepxx/sydney/scene"
)

/*
 * Constants for the controller.
 */
const (
	ARCHIVE_TIME_STAMP                           = "20060102-150405"
	BASE_DECIMAL                                 = 10
	BASE_HEX                                     = 16
	CONFIG_PATH                                  = "config/config.json"
	CONTENT_TYPE_PROMETHEUS_RESPONSE             = "text/plain; version=0.0.4; charset=utf-8"
	DECIMAL_PLACES_COORDINATES                   = 7
	LOCATION_BLOCK_SIZE                          = 8192
	PERMISSIONS_ACTIVITYDB           os.FileMode = 0644
	PERMISSIONS_IMAGEDB              os.FileMode = 0644
	PERMISSIONS_INDEXDB              os.FileMode = 0644
	PERMISSIONS_USERDB               os.FileMode = 0644
	PERMISSIONS_LOCATIONDB           os.FileMode = 0644
	TIMESTAMP_FORMAT                             = "2006-01-02T15:04:05.000Z07:00"
)

/*
 * Web representation of an authentication challenge.
 */
type webAuthChallengeStruct struct {
	communication.WebResponseStruct
	Nonce string
	Salt  string
}

/*
 * Web representation of a session token.
 */
type webTokenStruct struct {
	communication.WebResponseStruct
	Token string
}

/*
 * Web representation of a running activity.
 */
type webRunningActivityStruct struct {
	Zero       bool
	Duration   string
	DistanceKM string
	StepCount  uint64
	EnergyKJ   uint64
}

/*
 * Web representation of a cycling activity.
 */
type webCyclingActivityStruct struct {
	Zero       bool
	Duration   string
	DistanceKM string
	EnergyKJ   uint64
}

/*
 * Web representation of other activities.
 */
type webOtherActivityStruct struct {
	Zero     bool
	EnergyKJ uint64
}

/*
 * Web representation of an activity group.
 */
type webActivityGroupStruct struct {
	Begin    string
	End      string
	WeightKG string
	Running  webRunningActivityStruct
	Cycling  webCyclingActivityStruct
	Other    webOtherActivityStruct
}

/*
 * Web representation of activity statistics.
 */
type webActivityStatisticsStruct struct {
	Running webRunningActivityStruct
	Cycling webCyclingActivityStruct
	Other   webOtherActivityStruct
}

/*
 * Web representation of activity information.
 */
type webActivitiesStruct struct {
	Revision   uint64
	Activities []webActivityGroupStruct
	Statistics webActivityStatisticsStruct
}

/*
 * Web representation of statistics about a data set.
 */
type webDatasetStatsStruct struct {
	LocationCount     uint32
	Ordered           bool
	OrderedStrict     bool
	TimestampEarliest string
	TimestampLatest   string
}

/*
 * Web representation of a dataset modification report.
 */
type webDatasetModificationReportStruct struct {
	Status  communication.WebResponseStruct
	Before  webDatasetStatsStruct
	After   webDatasetStatsStruct
	Removed uint32
}

/*
 * Web representation of a migration report.
 */
type webMigrationReportStruct struct {
	Status   communication.WebResponseStruct
	Before   webDatasetStatsStruct
	Source   webDatasetStatsStruct
	Imported webDatasetStatsStruct
	After    webDatasetStatsStruct
}

/*
 * Web representation of live sensor position.
 */
type webSensorPositionStruct struct {
	Timestamp   string
	Latitude    string
	LatitudeE7  int64
	Longitude   string
	LongitudeE7 int64
}

/*
 * Web representation of live sensor state.
 */
type webSensorStateStruct struct {
	Id          string
	Description string
	Position    *webSensorPositionStruct
}

/*
 * Provides a no-op Close method for an io.ReadSeeker.
 */
type readSeekerWithNopCloserStruct struct {
	io.ReadSeeker
}

/*
 * Limits for concurrent requests.
 */
type limitsStruct struct {
	MaxAxis           uint32
	MaxPixels         uint64
	MaxRenderRequests uint32
	MaxTileRequests   uint32
}

/*
 * The configuration for the tile database.
 */
type tileDbConfigStruct struct {
	EvictRatio   float64
	ImageDB      string
	IndexDB      string
	MaxSizeBytes uint64
	MinEvictZoom uint8
}

/*
 * The configuration for the controller.
 */
type configStruct struct {
	ActivityDB     string
	Limits         limitsStruct
	LocationDB     string
	MapServer      string
	PrometheusPort string
	SessionExpiry  string
	TileDB         tileDbConfigStruct
	UseMap         bool
	UserDB         string
	WebServer      webserver.Config
}

/*
 * The controller for the visualizer.
 */
type controllerStruct struct {
	activities          meta.Activities
	activitiesLock      sync.RWMutex
	activitiesWriteLock sync.Mutex
	activityDBPath      string
	activityDBSize      atomic.Uint64
	config              configStruct
	imageDatabase       tiledb.ImageDatabase
	indexDatabase       tiledb.IndexDatabase
	locationDB          geodb.Database
	locationDBLock      sync.RWMutex
	positionManager     live.PositionManager
	tileServer          tileserver.OSMTileServer
	tileUtil            tileutil.TileUtil
	userDBPath          string
	userDBSize          atomic.Uint64
	userManager         user.Manager
	semRender           lsync.Semaphore
	semTile             lsync.Semaphore
	sessionManager      session.Manager
}

/*
 * The controller interface.
 */
type Controller interface {
	Operate(args []string)
	Prefetch(zoomLevel uint8)
}

/*
 * Provides a close method that does nothing.
 */
func (this *readSeekerWithNopCloserStruct) Close() error {
	return nil
}

/*
 * Acquires a semaphore.
 */
func (this *controllerStruct) acquire(sem lsync.Semaphore) {

	/*
	 * Check if semaphore exists.
	 */
	if sem != nil {
		sem.Acquire()
	}

}

/*
 * Check permission of a certain session.
 */
func (this *controllerStruct) checkPermission(encodedToken string, permission string) (bool, error) {
	result := false
	errResult := error(nil)
	name, err := this.userFromSessionToken(encodedToken)

	/*
	 * Check if session could be found.
	 */
	if err != nil {
		msg := err.Error()
		errResult = fmt.Errorf("Failed to obtain session: %s", msg)
	} else {
		um := this.userManager
		permitted, err := um.HasPermission(name, permission)

		/*
		 * Check if permission could be resolved.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Failed to check permission: %s", msg)
		} else {
			result = permitted
		}

	}

	return result, errResult
}

/*
 * Marshals an object into a JSON representation or an error.
 * Returns the appropriate MIME type and binary representation.
 */
func (this *controllerStruct) createJSON(obj any) (string, []byte) {
	contentType := "application/json; charset=utf-8"
	buffer, err := json.MarshalIndent(obj, "", "\t")

	/*
	 * Check if we got an error during marshalling.
	 */
	if err != nil {
		conf := this.config
		confServer := conf.WebServer
		contentType = confServer.ErrorMime
		errString := err.Error()
		bufString := bytes.NewBufferString(errString)
		buffer = bufString.Bytes()
	}

	return contentType, buffer
}

/*
 * Releases a semaphore.
 */
func (this *controllerStruct) release(sem lsync.Semaphore) {

	/*
	 * Check if semaphore exists.
	 */
	if sem != nil {
		sem.Release()
	}

}

/*
 * Obtain the user a certain session belongs to.
 */
func (this *controllerStruct) userFromSessionToken(encodedToken string) (string, error) {
	enc := base64.StdEncoding
	tokenBuffer, err := enc.DecodeString(encodedToken)
	result := ""
	errResult := error(nil)

	/*
	 * Check if token could be decoded.
	 */
	if err != nil {
		errResult = fmt.Errorf("%s", "Failed to decode session token.")
	} else {
		sm := this.sessionManager
		t := sm.CreateToken(tokenBuffer)
		name, err := sm.UserName(t)

		/*
		 * Check if session could be found.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Failed to obtain session: %s", msg)
		} else {
			result = name
		}

	}

	return result, errResult
}

/*
 * Add activity information to database.
 */
func (this *controllerStruct) addActivityHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "activity-write")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		beginIn := request.Params["begin"]
		begin, err := filter.ParseTime(beginIn, false, false)

		/*
		 * The begin time has to be filled in correctly.
		 */
		if err != nil {
			reason := "Failed to add activity: Could not parse the begin time."

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			weightKG := request.Params["weightkg"]
			runningDurationIn := request.Params["runningduration"]
			runningDuration := time.Duration(0)
			errRunningDuration := error(nil)

			/*
			 * Parse running duration.
			 */
			if runningDurationIn != "" {
				runningDuration, errRunningDuration = time.ParseDuration(runningDurationIn)
			}

			runningDistanceKM := request.Params["runningdistancekm"]
			runningStepCountIn := request.Params["runningstepcount"]
			runningStepCount := uint64(0)
			errRunningStepCount := error(nil)

			/*
			 * Parse running step count.
			 */
			if runningStepCountIn != "" {
				runningStepCount, errRunningStepCount = strconv.ParseUint(runningStepCountIn, BASE_DECIMAL, 64)
			}

			runningEnergyKJIn := request.Params["runningenergykj"]
			runningEnergyKJ := uint64(0)
			errRunningEnergyKJ := error(nil)

			/*
			 * Parse running energy.
			 */
			if runningEnergyKJIn != "" {
				runningEnergyKJ, errRunningEnergyKJ = strconv.ParseUint(runningEnergyKJIn, BASE_DECIMAL, 64)
			}

			cyclingDurationIn := request.Params["cyclingduration"]
			cyclingDuration := time.Duration(0)
			errCyclingDuration := error(nil)

			/*
			 * Parse cycling duration.
			 */
			if cyclingDurationIn != "" {
				cyclingDuration, errCyclingDuration = time.ParseDuration(cyclingDurationIn)
			}

			cyclingDistanceKM := request.Params["cyclingdistancekm"]
			cyclingEnergyKJIn := request.Params["cyclingenergykj"]
			cyclingEnergyKJ := uint64(0)
			errCyclingEnergyKJ := error(nil)

			/*
			 * Parse cycling energy.
			 */
			if cyclingEnergyKJIn != "" {
				cyclingEnergyKJ, errCyclingEnergyKJ = strconv.ParseUint(cyclingEnergyKJIn, BASE_DECIMAL, 64)
			}

			otherEnergyKJIn := request.Params["otherenergykj"]
			otherEnergyKJ := uint64(0)
			errOtherEnergyKJ := error(nil)

			/*
			 * Parse other energy.
			 */
			if otherEnergyKJIn != "" {
				otherEnergyKJ, errOtherEnergyKJ = strconv.ParseUint(otherEnergyKJIn, BASE_DECIMAL, 64)
			}

			/*
			 * Check for parse errors.
			 */
			if errRunningDuration != nil {
				reason := "Invalid value for running duration."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else if errRunningStepCount != nil {
				reason := "Invalid value for running step count."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else if errRunningEnergyKJ != nil {
				reason := "Invalid value for running energy."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else if errCyclingDuration != nil {
				reason := "Invalid value for cycling duration."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else if errCyclingEnergyKJ != nil {
				reason := "Invalid value for cycling energy."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else if errOtherEnergyKJ != nil {
				reason := "Invalid value for other energy."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {

				/*
				 * Create activity info.
				 */
				info := meta.ActivityInfo{
					Begin:             begin,
					WeightKG:          weightKG,
					RunningDuration:   runningDuration,
					RunningDistanceKM: runningDistanceKM,
					RunningStepCount:  runningStepCount,
					RunningEnergyKJ:   runningEnergyKJ,
					CyclingDuration:   cyclingDuration,
					CyclingDistanceKM: cyclingDistanceKM,
					CyclingEnergyKJ:   cyclingEnergyKJ,
					OtherEnergyKJ:     otherEnergyKJ,
				}

				this.activitiesLock.Lock()
				activities := this.activities
				err := activities.Add(&info)

				/*
				 * Check if activity was added.
				 */
				if err != nil {
					msg := err.Error()
					reason := fmt.Sprintf("Failed to add activity: %s", msg)

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  reason,
					}

				} else {
					err = this.syncActivityDB()

					/*
					 * Check if activity database was synchronized.
					 */
					if err != nil {
						msg := err.Error()
						reason := fmt.Sprintf("Failed to synchronize activity database: %s", msg)

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else {

						/*
						 * Indicate success.
						 */
						wr = communication.WebResponseStruct{
							Success: true,
							Reason:  "",
						}

					}

				}

				this.activitiesLock.Unlock()
			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Adds a permission to an existing user.
 */
func (this *controllerStruct) adminAddPermissionHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		name := request.Params["name"]
		permission := request.Params["permission"]
		um := this.userManager
		err := um.AddPermission(name, permission)

		/*
		 * Check if permission has been added.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to add permission: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			err = this.syncUserDB()

			/*
			 * Check if something went wrong.
			 */
			if err != nil {
				msg := err.Error()

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  msg,
				}

			} else {

				/*
				 * Indicate success.
				 */
				wr = communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Adds a public key to an existing user.
 */
func (this *controllerStruct) adminAddPublicKeyHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		now := time.Now()
		creationTime := now.UTC()
		name := request.Params["name"]
		description := request.Params["description"]
		pemData := request.Params["pemdata"]
		pemDataBytes := []byte(pemData)
		um := this.userManager
		err := um.AddPublicKey(name, creationTime, description, pemDataBytes)

		/*
		 * Check if public key has been added.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to add public key: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			err = this.syncUserDB()

			/*
			 * Check if something went wrong.
			 */
			if err != nil {
				msg := err.Error()

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  msg,
				}

			} else {

				/*
				 * Indicate success.
				 */
				wr = communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Creates a device token for an existing user.
 */
func (this *controllerStruct) adminCreateDeviceTokenHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		tokens := communication.WebDeviceTokensStruct{}
		now := time.Now()
		creationTime := now.UTC()
		name := request.Params["name"]
		description := request.Params["description"]
		um := this.userManager
		token, err := um.CreateDeviceToken(name, creationTime, description)

		/*
		 * Check if device token has been created.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to create device token: %s", msg)

			/*
			 * Indicate failure.
			 */
			tokens = communication.WebDeviceTokensStruct{

				WebResponseStruct: communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				},
			}

		} else {
			err = this.syncUserDB()

			/*
			 * Check if something went wrong.
			 */
			if err != nil {
				msg := err.Error()

				/*
				 * Indicate failure.
				 */
				tokens = communication.WebDeviceTokensStruct{

					WebResponseStruct: communication.WebResponseStruct{
						Success: false,
						Reason:  msg,
					},
				}

			} else {
				creationTimeString := creationTime.Format(time.RFC3339)
				tokenValue := token.Token()
				tokenString := fmt.Sprintf("%016x", tokenValue)

				/*
				 * Create device token.
				 */
				deviceToken := communication.WebDeviceTokenStruct{
					CreationTime: creationTimeString,
					Description:  description,
					Token:        tokenString,
				}

				/*
				 * Create device tokens.
				 */
				deviceTokens := []communication.WebDeviceTokenStruct{
					deviceToken,
				}

				/*
				 * Indicate success.
				 */
				tokens = communication.WebDeviceTokensStruct{

					WebResponseStruct: communication.WebResponseStruct{
						Success: true,
						Reason:  "",
					},

					DeviceTokens: deviceTokens,
				}

			}

		}

		mimeType, buffer := this.createJSON(tokens)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Creates a new user account.
 */
func (this *controllerStruct) adminCreateUserHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		um := this.userManager
		err := um.CreateUser(name)
		wr := communication.WebResponseStruct{}

		/*
		 * Check if user has been created.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to create user: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			err = this.syncUserDB()

			/*
			 * Check if something went wrong.
			 */
			if err != nil {
				msg := err.Error()

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  msg,
				}

			} else {

				/*
				 * Indicate success.
				 */
				wr = communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Returns the list of device tokens of a certain user.
 */
func (this *controllerStruct) adminGetDeviceTokensHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		um := this.userManager
		deviceTokens, err := um.DeviceTokens(name)
		success := true
		reason := ""

		/*
		 * Check if permissions could get retrieved.
		 */
		if err != nil {
			success = false
			reason = err.Error()
		}

		numDeviceTokens := len(deviceTokens)
		webDeviceTokens := make([]communication.WebDeviceTokenStruct, numDeviceTokens)

		/*
		 * Convert device tokens to strings.
		 */
		for i, deviceToken := range deviceTokens {
			creationTime := deviceToken.CreationTime()
			creationTimeString := creationTime.Format(time.RFC3339)
			descriptionString := deviceToken.Description()
			token := deviceToken.Token()
			tokenString := fmt.Sprintf("%016x", token)

			/*
			 * Create web representation of device token.
			 */
			webDeviceToken := communication.WebDeviceTokenStruct{
				CreationTime: creationTimeString,
				Description:  descriptionString,
				Token:        tokenString,
			}

			webDeviceTokens[i] = webDeviceToken
		}

		/*
		 * Create data structure for web-based representation of device tokens.
		 */
		webDeviceTokensStruct := communication.WebDeviceTokensStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: success,
				Reason:  reason,
			},

			DeviceTokens: webDeviceTokens,
		}

		mimeType, buffer := this.createJSON(webDeviceTokensStruct)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Returns the list of permissions of a certain user.
 */
func (this *controllerStruct) adminGetPermissionsHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		um := this.userManager
		permissions, err := um.Permissions(name)
		reason := ""
		success := err == nil

		/*
		 * Check if permissions could get retrieved.
		 */
		if !success {
			reason = err.Error()
		}

		/*
		 * Create data structure for web-based representation of permissions.
		 */
		webPermissions := communication.WebPermissionsStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: success,
				Reason:  reason,
			},

			Permissions: permissions,
		}

		mimeType, buffer := this.createJSON(webPermissions)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Returns the PEM representation of a particular public key of a certain user.
 */
func (this *controllerStruct) adminGetPublicKeyHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		id := request.Params["id"]
		errResult := error(nil)
		idx, errKeyId := strconv.ParseUint(id, BASE_DECIMAL, 64)
		pemDataString := ""

		/*
		 * Check if key id is valid.
		 */
		if errKeyId != nil {
			msg := errKeyId.Error()
			errResult = fmt.Errorf("Error parsing index: %s", msg)
		} else {
			um := this.userManager
			publicKeys, err := um.PublicKeys(name)

			/*
			* Check if public keys could get retrieved.
			 */
			if err != nil {
				msg := err.Error()
				errResult = fmt.Errorf("Failed to retrieve public keys from user %s: %s", name, msg)
			} else {
				numPublicKeys := len(publicKeys)
				numPublicKeys64 := uint64(numPublicKeys)

				/*
				 * Check if index is in range.
				 */
				if idx >= numPublicKeys64 {
					errResult = fmt.Errorf("Failed to retrieve public keys #%d from user %s: Only has %d keys.", idx, name, numPublicKeys)
				} else {
					publicKey := publicKeys[idx]
					pemData := publicKey.ExportPEM()
					pemDataString = string(pemData)
				}

			}

		}

		success := errResult == nil
		reason := ""

		/*
		 * Include error message on error.
		 */
		if !success {
			reason = errResult.Error()
		}

		/*
		 * Create data structure for web-based representation of public keys.
		 */
		webPublicKeyPemDataStruct := communication.WebPublicKeyPemDataStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: success,
				Reason:  reason,
			},

			PemData: pemDataString,
		}

		mimeType, buffer := this.createJSON(webPublicKeyPemDataStruct)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Returns the list of public keys of a certain user.
 */
func (this *controllerStruct) adminGetPublicKeysHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		um := this.userManager
		publicKeys, err := um.PublicKeys(name)
		success := err == nil
		reason := ""

		/*
		 * Check if public keys could get retrieved.
		 */
		if !success {
			reason = err.Error()
		}

		numPublicKeys := len(publicKeys)
		webPublicKeys := make([]communication.WebPublicKeyStruct, numPublicKeys)
		enc := base64.StdEncoding

		/*
		 * Create web representation for each public key.
		 */
		for i, publicKey := range publicKeys {
			creationTime := publicKey.CreationTime()
			creationTimeString := creationTime.Format(time.RFC3339)
			descriptionString := publicKey.Description()
			hash := publicKey.Hash()
			hashBuffer := hash[:]
			hashString := enc.EncodeToString(hashBuffer)
			representation := publicKey.Representation()
			representationString := representation.String()

			/*
			 * Create public key entry.
			 */
			webPublicKey := communication.WebPublicKeyStruct{
				CreationTime:   creationTimeString,
				Description:    descriptionString,
				Hash:           hashString,
				Representation: representationString,
			}

			webPublicKeys[i] = webPublicKey
		}

		/*
		 * Create data structure for web-based representation of public keys.
		 */
		webPublicKeysStruct := communication.WebPublicKeysStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: success,
				Reason:  reason,
			},

			PublicKeys: webPublicKeys,
		}

		mimeType, buffer := this.createJSON(webPublicKeysStruct)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Returns the list of users on this server.
 */
func (this *controllerStruct) adminGetUsersHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		um := this.userManager
		users := um.Users()
		mimeType, buffer := this.createJSON(users)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Checks whether a certain user has a certain device token associated.
 */
func (this *controllerStruct) adminHasDeviceTokenHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		deviceTokenString := request.Params["devicetoken"]
		deviceToken, errDeviceToken := strconv.ParseUint(deviceTokenString, BASE_HEX, 64)
		result := false
		errResult := error(nil)

		/*
		 * Check if device token could be parsed.
		 */
		if errDeviceToken != nil {
			errResult = fmt.Errorf("Failed to parse device token")
		} else {
			um := this.userManager
			hasDeviceToken, err := um.HasDeviceToken(name, deviceToken)

			/*
			 * Check if device token could be checked.
			 */
			if err != nil {
				msg := err.Error()
				errResult = fmt.Errorf("Failed to check for device token: %s", msg)
			} else {
				result = hasDeviceToken
			}

		}

		success := errResult == nil
		reason := ""

		/*
		 * If error occurred, determine reason.
		 */
		if !success {
			reason = errResult.Error()
		}

		/*
		 * Create web representation of boolean result.
		 */
		webBooleanResult := communication.WebBooleanResultStruct{
			Success: success,
			Reason:  reason,
			Value:   result,
		}

		mimeType, buffer := this.createJSON(webBooleanResult)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Checks whether a certain user has a certain permission.
 */
func (this *controllerStruct) adminHasPermissionHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		name := request.Params["name"]
		permission := request.Params["permission"]
		result := false
		errResult := error(nil)
		um := this.userManager
		hasPermission, err := um.HasPermission(name, permission)

		/*
		 * Check if permission could be checked.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Failed to check for permission: %s", msg)
		} else {
			result = hasPermission
		}

		success := errResult == nil
		reason := ""

		/*
		 * If error occurred, determine reason.
		 */
		if !success {
			reason = errResult.Error()
		}

		/*
		 * Create web representation of boolean result.
		 */
		webBooleanResult := communication.WebBooleanResultStruct{
			Success: success,
			Reason:  reason,
			Value:   result,
		}

		mimeType, buffer := this.createJSON(webBooleanResult)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Removes a device token from an existing user.
 */
func (this *controllerStruct) adminRemoveDeviceTokenHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		name := request.Params["name"]
		deviceTokenString := request.Params["devicetoken"]
		deviceToken, err := strconv.ParseUint(deviceTokenString, BASE_HEX, 64)

		/*
		 * Check if device token could be parsed.
		 */
		if err != nil {
			reason := fmt.Sprintf("Failed to parse device token: '%s'", deviceTokenString)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			um := this.userManager
			err := um.RemoveDeviceToken(name, deviceToken)

			/*
			* Check if device token has been removed.
			 */
			if err != nil {
				msg := err.Error()
				reason := fmt.Sprintf("Failed to remove device token: %s", msg)

				/*
				* Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {
				err = this.syncUserDB()

				/*
				* Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()

					/*
					* Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  msg,
					}

				} else {

					/*
					* Indicate success.
					 */
					wr = communication.WebResponseStruct{
						Success: true,
						Reason:  "",
					}

				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Removes the password from an existing user.
 */
func (this *controllerStruct) adminRemovePasswordHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		currentUser, err := this.userFromSessionToken(token)

		/*
		 * Check if user could be obtained.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to obtain user from session token: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			name := request.Params["name"]
			protected := (name == currentUser)
			um := this.userManager
			err := um.RemovePassword(name, protected)

			/*
			 * Check if password has been removed.
			 */
			if err != nil {
				msg := err.Error()
				reason := fmt.Sprintf("Failed to remove password: %s", msg)

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {
				sm := this.sessionManager
				sm.InvalidateByName(name)
				err = this.syncUserDB()

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  msg,
					}

				} else {

					/*
					 * Indicate success.
					 */
					wr = communication.WebResponseStruct{
						Success: true,
						Reason:  "",
					}

				}

			}
		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Removes a permission from an existing user.
 */
func (this *controllerStruct) adminRemovePermissionHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		currentUser, err := this.userFromSessionToken(token)

		/*
		 * Check if user could be obtained.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to obtain user from session token: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			name := request.Params["name"]
			permission := request.Params["permission"]

			/*
			 * Prevent user from revoking their own "admin" permission.
			 */
			if (name == currentUser) && (permission == "admin") {
				reason := "Failed to remove permission: Administrators may not revoke their own admin permission."

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {
				um := this.userManager
				err := um.RemovePermission(name, permission)

				/*
				 * Check if permission has been removed.
				 */
				if err != nil {
					msg := err.Error()
					reason := fmt.Sprintf("Failed to remove permission: %s", msg)

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  reason,
					}

				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  msg,
						}

					} else {

						/*
						 * Indicate success.
						 */
						wr = communication.WebResponseStruct{
							Success: true,
							Reason:  "",
						}

					}

				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Removes a public key from an existing user.
 */
func (this *controllerStruct) adminRemovePublicKeyHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		idString := request.Params["id"]
		id, err := strconv.ParseUint(idString, BASE_DECIMAL, 64)

		/*
		 * Check if index could be parsed.
		 */
		if err != nil {
			reason := fmt.Sprintf("Failed to parse index: '%s'", idString)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			currentUser, err := this.userFromSessionToken(token)

			/*
			* Check if user could be obtained.
			 */
			if err != nil {
				msg := err.Error()
				reason := fmt.Sprintf("Failed to obtain user from session token: %s", msg)

				/*
				* Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {
				name := request.Params["name"]
				protected := (name == currentUser)
				um := this.userManager
				err := um.RemovePublicKey(name, id, protected)

				/*
				 * Check if public key has been removed.
				 */
				if err != nil {
					msg := err.Error()
					reason := fmt.Sprintf("Failed to remove public key: %s", msg)

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  reason,
					}

				} else {
					sm := this.sessionManager
					sm.InvalidateByName(name)
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  msg,
						}

					} else {

						/*
						 * Indicate success.
						 */
						wr = communication.WebResponseStruct{
							Success: true,
							Reason:  "",
						}

					}

				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Removes an existing user account.
 */
func (this *controllerStruct) adminRemoveUserHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		currentUser, err := this.userFromSessionToken(token)

		/*
		 * Check if user could be obtained.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to obtain user from session token: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			name := request.Params["name"]
			protected := (name == currentUser)
			um := this.userManager
			err := um.RemoveUser(name, protected)

			/*
			 * Check if user has been removed.
			 */
			if err != nil {
				msg := err.Error()
				reason := fmt.Sprintf("Failed to remove user: %s", msg)

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {
				sm := this.sessionManager
				sm.InvalidateByName(name)
				err = this.syncUserDB()

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  msg,
					}

				} else {

					/*
					 * Indicate success.
					 */
					wr = communication.WebResponseStruct{
						Success: true,
						Reason:  "",
					}

				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Sets the password for an existing user.
 */
func (this *controllerStruct) adminSetPasswordHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "admin")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		name := request.Params["name"]
		password := request.Params["password"]
		um := this.userManager
		err := um.SetPassword(name, password)

		/*
		 * Check if password has been set.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to set password: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			sm := this.sessionManager
			sm.InvalidateByName(name)
			err = this.syncUserDB()

			/*
			 * Check if something went wrong.
			 */
			if err != nil {
				msg := err.Error()

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  msg,
				}

			} else {

				/*
				 * Indicate success.
				 */
				wr = communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Client requests to terminate a session.
 */
func (this *controllerStruct) authLogoutHandler(request webserver.HttpRequest) webserver.HttpResponse {
	enc := base64.StdEncoding
	tokenIn := request.Params["token"]
	tokenBuffer, err := enc.DecodeString(tokenIn)
	wr := communication.WebResponseStruct{}

	/*
	 * Check if token could be decoded.
	 */
	if err != nil {

		/*
		 * Indicate failure.
		 */
		wr = communication.WebResponseStruct{
			Success: false,
			Reason:  "Failed to decode session token.",
		}

	} else {
		sm := this.sessionManager
		token := sm.CreateToken(tokenBuffer)
		err = sm.Terminate(token)

		/*
		 * Check if session was terminated.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to terminate session: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {

			/*
			 * Indicate success.
			 */
			wr = communication.WebResponseStruct{
				Success: true,
				Reason:  "",
			}

		}

	}

	mimeType, buffer := this.createJSON(wr)

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": mimeType},
		StatusCode: http.StatusOK,
		Body:       buffer,
	}

	return response
}

/*
 * Client requests to obtain a challenge to authenticate as a user.
 */
func (this *controllerStruct) authRequestHandler(request webserver.HttpRequest) webserver.HttpResponse {
	name := request.Params["name"]
	wac := webAuthChallengeStruct{}
	sm := this.sessionManager
	c, err := sm.Challenge(name)

	/*
	 * Check if challenge was created.
	 */
	if err != nil {
		msg := err.Error()
		reason := fmt.Sprintf("Failed to create challenge: %s", msg)

		/*
		 * Indicate failure.
		 */
		wac = webAuthChallengeStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			},

			Nonce: "",
			Salt:  "",
		}

	} else {
		enc := base64.StdEncoding
		nonce := c.Nonce()
		salt := c.Salt()
		nonceString := enc.EncodeToString(nonce[:])
		saltString := enc.EncodeToString(salt[:])

		/*
		 * Create authentication challenge.
		 */
		wac = webAuthChallengeStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: true,
				Reason:  "",
			},

			Nonce: nonceString,
			Salt:  saltString,
		}

	}

	mimeType, buffer := this.createJSON(wac)

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": mimeType},
		StatusCode: http.StatusOK,
		Body:       buffer,
	}

	return response
}

/*
 * Client sends authentication response to obtain session token.
 */
func (this *controllerStruct) authResponseHandler(request webserver.HttpRequest) webserver.HttpResponse {
	enc := base64.StdEncoding
	name := request.Params["name"]
	hashIn := request.Params["hash"]
	responseToken := webTokenStruct{}
	hash, err := enc.DecodeString(hashIn)

	/*
	 * Check if hash could be decoded.
	 */
	if err != nil {

		/*
		 * Indicate failure.
		 */
		responseToken = webTokenStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: false,
				Reason:  "Failed to decode hash value.",
			},

			Token: "",
		}

	} else {
		sm := this.sessionManager
		t, err := sm.ResponseHash(name, hash)

		/*
		 * Check if session was created.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to create session: %s", msg)

			/*
			 * Indicate failure.
			 */
			responseToken = webTokenStruct{

				WebResponseStruct: communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				},

				Token: "",
			}

		} else {
			token := t.Token()
			tokenSlice := token[:]
			tokenString := enc.EncodeToString(tokenSlice)

			/*
			 * Create data structure for session token.
			 */
			responseToken = webTokenStruct{

				WebResponseStruct: communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				},

				Token: tokenString,
			}

		}

	}

	mimeType, buffer := this.createJSON(responseToken)

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": mimeType},
		StatusCode: http.StatusOK,
		Body:       buffer,
	}

	return response
}

/*
 * Client sends public-key authentication response to obtain session token.
 */
func (this *controllerStruct) authResponsePublicKeyHandler(request webserver.HttpRequest) webserver.HttpResponse {
	enc := base64.StdEncoding
	name := request.Params["name"]
	signatureIn := request.Params["signature"]
	responseToken := webTokenStruct{}
	signature, err := enc.DecodeString(signatureIn)

	/*
	 * Check if hash could be decoded.
	 */
	if err != nil {

		/*
		 * Indicate failure.
		 */
		responseToken = webTokenStruct{

			WebResponseStruct: communication.WebResponseStruct{
				Success: false,
				Reason:  "Failed to decode hash value.",
			},

			Token: "",
		}

	} else {
		sm := this.sessionManager
		t, err := sm.ResponseSignature(name, signature)

		/*
		 * Check if session was created.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to create session: %s", msg)

			/*
			 * Indicate failure.
			 */
			responseToken = webTokenStruct{

				WebResponseStruct: communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				},

				Token: "",
			}

		} else {
			token := t.Token()
			tokenString := enc.EncodeToString(token[:])

			/*
			 * Create data structure for session token.
			 */
			responseToken = webTokenStruct{

				WebResponseStruct: communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				},

				Token: tokenString,
			}

		}

	}

	mimeType, buffer := this.createJSON(responseToken)

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": mimeType},
		StatusCode: http.StatusOK,
		Body:       buffer,
	}

	return response
}

/*
 * Export activity data as CSV.
 */
func (this *controllerStruct) exportActivityCsvHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "activity-read")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime
		this.activitiesLock.RLock()
		activities := this.activities
		rs, err := activities.ExportCSV()
		this.activitiesLock.RUnlock()

		/*
		 * Check if error occured during export.
		 */
		if err != nil {
			msg := err.Error()

			/*
			 * Create HTTP response.
			 */
			response = webserver.HttpResponse{
				Header:     map[string]string{"Content-type": contentType},
				StatusCode: http.StatusInternalServerError,
				Body:       []byte(msg),
			}

		} else {

			/*
			 * Provide dummy close method.
			 */
			rsc := &readSeekerWithNopCloserStruct{
				rs,
			}

			creationTime := time.Now()
			timeStamp := creationTime.Format(ARCHIVE_TIME_STAMP)
			fileName := fmt.Sprintf("activities-%s.csv", timeStamp)
			disposition := fmt.Sprintf("attachment; filename=\"%s\"", fileName)

			/*
			 * Create HTTP response.
			 */
			response = webserver.HttpResponse{

				Header: map[string]string{
					"Content-disposition": disposition,
					"Content-type":        "text/csv",
				},

				ContentReadSeekCloser: rsc,
			}

		}

	}

	return response
}

/*
 * Export the contents of the GeoDB location database.
 */
func (this *controllerStruct) exportGeoDBContentHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	format := request.Params["format"]
	permA, errA := this.checkPermission(token, "geodb-read")
	permB, errB := this.checkPermission(token, "geodb-download")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if errA != nil {
		msg := errA.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if errB != nil {
		msg := errB.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !permA || !permB {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		customMsgBuf := bytes.NewBufferString("Database not accessible.")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create default HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusInternalServerError,
			Body:       customMsgBytes,
		}

		db := this.locationDB

		/*
		 * Make sure database exists.
		 */
		if db != nil {

			switch format {
			case "csv":
				contentProvider := db.SerializeCSV()
				creationTime := time.Now()
				timeStamp := creationTime.Format(ARCHIVE_TIME_STAMP)
				fileName := fmt.Sprintf("locations-%s.csv", timeStamp)
				disposition := fmt.Sprintf("attachment; filename=\"%s\"", fileName)

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{

					Header: map[string]string{
						"Content-disposition": disposition,
						"Content-type":        "text/csv",
					},

					StatusCode:        http.StatusOK,
					ContentReadCloser: contentProvider,
				}

			case "gpx", "gpx-pretty":
				pretty := format == "gpx-pretty"
				contentProvider := db.SerializeXML(pretty)
				creationTime := time.Now()
				timeStamp := creationTime.Format(ARCHIVE_TIME_STAMP)
				fileName := fmt.Sprintf("locations-%s.gpx", timeStamp)
				disposition := fmt.Sprintf("attachment; filename=\"%s\"", fileName)

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{

					Header: map[string]string{
						"Content-disposition": disposition,
						"Content-type":        "application/gpx+xml",
					},

					StatusCode:        http.StatusOK,
					ContentReadCloser: contentProvider,
				}

			case "json", "json-pretty":
				pretty := format == "json-pretty"
				contentProvider := db.SerializeJSON(pretty)
				creationTime := time.Now()
				timeStamp := creationTime.Format(ARCHIVE_TIME_STAMP)
				fileName := fmt.Sprintf("locations-%s.json", timeStamp)
				disposition := fmt.Sprintf("attachment; filename=\"%s\"", fileName)

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{

					Header: map[string]string{
						"Content-disposition": disposition,
						"Content-type":        "application/json; charset=utf-8",
					},

					StatusCode:        http.StatusOK,
					ContentReadCloser: contentProvider,
				}

			case "opengeodb":
				contentProvider := db.SerializeOpenGeoDB()
				creationTime := time.Now()
				timeStamp := creationTime.Format(ARCHIVE_TIME_STAMP)
				fileName := fmt.Sprintf("locations-%s.geodb", timeStamp)
				disposition := fmt.Sprintf("attachment; filename=\"%s\"", fileName)

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{

					Header: map[string]string{
						"Content-disposition": disposition,
						"Content-type":        "application/octet-stream",
					},

					StatusCode:            http.StatusOK,
					ContentReadSeekCloser: contentProvider,
				}

			default:
				msg := fmt.Sprintf("Unknown format: '%s'", format)
				msgBuf := bytes.NewBufferString(msg)
				msgBytes := msgBuf.Bytes()

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{
					Header:     map[string]string{"Content-type": contentType},
					StatusCode: http.StatusBadRequest,
					Body:       msgBytes,
				}

			}

		}

	}

	return response
}

/*
 * Retrieve all activity information from database.
 */
func (this *controllerStruct) getActivitiesHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "activity-read")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		this.activitiesLock.RLock()
		activities := this.activities
		revision := activities.Revision()
		numActivities := activities.Length()
		webActivityGroups := make([]webActivityGroupStruct, 0)
		timeFormat := time.RFC3339

		/*
		 * Iterate over all activities.
		 */
		for id := uint32(0); id < numActivities; id++ {
			activityGroup, err := activities.Get(id)

			/*
			 * Check if activity group was found.
			 */
			if err == nil {
				runningActivity := activityGroup.Running()
				runningZero := runningActivity.Zero()
				runningDuration := runningActivity.Duration()
				runningDurationString := runningDuration.String()
				runningDistanceKMString := runningActivity.DistanceKM()
				runningStepCount := runningActivity.StepCount()
				runningEnergyKJ := runningActivity.EnergyKJ()

				/*
				 * Create data structure representing running activity.
				 */
				webRunningActivity := webRunningActivityStruct{
					Zero:       runningZero,
					Duration:   runningDurationString,
					DistanceKM: runningDistanceKMString,
					StepCount:  runningStepCount,
					EnergyKJ:   runningEnergyKJ,
				}

				cyclingActivity := activityGroup.Cycling()
				cyclingZero := cyclingActivity.Zero()
				cyclingDuration := cyclingActivity.Duration()
				cyclingDurationString := cyclingDuration.String()
				cyclingDistanceKMString := cyclingActivity.DistanceKM()
				cyclingEnergyKJ := cyclingActivity.EnergyKJ()

				/*
				 * Create data structure representing cycling activity.
				 */
				webCyclingActivity := webCyclingActivityStruct{
					Zero:       cyclingZero,
					Duration:   cyclingDurationString,
					DistanceKM: cyclingDistanceKMString,
					EnergyKJ:   cyclingEnergyKJ,
				}

				otherActivity := activityGroup.Other()
				otherZero := otherActivity.Zero()
				otherEnergyKJ := otherActivity.EnergyKJ()

				/*
				 * Create data structure representing other activities.
				 */
				webOtherActivity := webOtherActivityStruct{
					Zero:     otherZero,
					EnergyKJ: otherEnergyKJ,
				}

				begin := activityGroup.Begin()
				beginString := begin.Format(timeFormat)
				end, _ := activities.End(id)
				endString := end.Format(timeFormat)
				weightKGString := activityGroup.WeightKG()

				/*
				 * Create data structure representing activity group.
				 */
				webActivityGroup := webActivityGroupStruct{
					Begin:    beginString,
					End:      endString,
					WeightKG: weightKGString,
					Running:  webRunningActivity,
					Cycling:  webCyclingActivity,
					Other:    webOtherActivity,
				}

				webActivityGroups = append(webActivityGroups, webActivityGroup)
			}

		}

		activityStatistics := activities.Statistics()
		runningActivity := activityStatistics.Running()
		runningZero := runningActivity.Zero()
		runningDuration := runningActivity.Duration()
		runningDurationString := runningDuration.String()
		runningDistanceKMString := runningActivity.DistanceKM()
		runningStepCount := runningActivity.StepCount()
		runningEnergyKJ := runningActivity.EnergyKJ()

		/*
		 * Create data structure representing running activity.
		 */
		webRunningActivity := webRunningActivityStruct{
			Zero:       runningZero,
			Duration:   runningDurationString,
			DistanceKM: runningDistanceKMString,
			StepCount:  runningStepCount,
			EnergyKJ:   runningEnergyKJ,
		}

		cyclingActivity := activityStatistics.Cycling()
		cyclingZero := cyclingActivity.Zero()
		cyclingDuration := cyclingActivity.Duration()
		cyclingDurationString := cyclingDuration.String()
		cyclingDistanceKMString := cyclingActivity.DistanceKM()
		cyclingEnergyKJ := cyclingActivity.EnergyKJ()

		/*
		 * Create data structure representing cycling activity.
		 */
		webCyclingActivity := webCyclingActivityStruct{
			Zero:       cyclingZero,
			Duration:   cyclingDurationString,
			DistanceKM: cyclingDistanceKMString,
			EnergyKJ:   cyclingEnergyKJ,
		}

		otherActivity := activityStatistics.Other()
		otherZero := otherActivity.Zero()
		otherEnergyKJ := otherActivity.EnergyKJ()

		/*
		 * Create data structure representing other activities.
		 */
		webOtherActivity := webOtherActivityStruct{
			Zero:     otherZero,
			EnergyKJ: otherEnergyKJ,
		}

		/*
		 * Create data structure representing overall activity statistics.
		 */
		webActivityStatistics := webActivityStatisticsStruct{
			Running: webRunningActivity,
			Cycling: webCyclingActivity,
			Other:   webOtherActivity,
		}

		this.activitiesLock.RUnlock()

		/*
		 * Create data structure representing all activity information.
		 */
		webActivities := webActivitiesStruct{
			Revision:   revision,
			Activities: webActivityGroups,
			Statistics: webActivityStatistics,
		}

		mimeType, buffer := this.createJSON(webActivities)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Obtain statistics from the GeoDB location database.
 */
func (this *controllerStruct) getGeoDBStatsHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "geodb-read")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		datasetStats := webDatasetStatsStruct{}
		gu := geoutil.Create()
		db := this.locationDB
		this.locationDBLock.RLock()
		stats, err := gu.GeoDBStats(db)
		this.locationDBLock.RUnlock()

		/*
		 * Make sure that no error occured.
		 */
		if err == nil {
			locationCount := stats.LocationCount()
			ordered := stats.Ordered()
			orderedStrict := stats.OrderedStrict()
			timestampEarliest := stats.TimestampEarliest()
			timestampLatest := stats.TimestampLatest()
			timestampEarliestString := ""
			timestampLatestString := ""

			/*
			 * Check if timestamps are defined.
			 */
			if timestampEarliest <= timestampLatest {
				timestampEarliestTime := gu.MillisecondsToTime(timestampEarliest)
				timestampEarliestString = timestampEarliestTime.Format(TIMESTAMP_FORMAT)
				timestampLatestTime := gu.MillisecondsToTime(timestampLatest)
				timestampLatestString = timestampLatestTime.Format(TIMESTAMP_FORMAT)
			}

			/*
			 * Create dataset statistics.
			 */
			datasetStats = webDatasetStatsStruct{
				LocationCount:     locationCount,
				Ordered:           ordered,
				OrderedStrict:     orderedStrict,
				TimestampEarliest: timestampEarliestString,
				TimestampLatest:   timestampLatestString,
			}

		}

		mimeType, buffer := this.createJSON(datasetStats)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Obtains the live position of sensors.
 */
func (this *controllerStruct) getLivePositionHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "get-live-position")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		positionManager := this.positionManager
		users := positionManager.Users()
		sensorStates := []webSensorStateStruct{}

		/*
		 * Iterate over all users.
		 */
		for _, user := range users {
			userName := user.Name()
			devices := user.Devices()

			/*
			 * Iterate over all devices.
			 */
			for i, device := range devices {
				deviceId := fmt.Sprintf("%s/%d", userName, i)
				description := device.Description()
				position := device.Position()
				sensorPosition := (*webSensorPositionStruct)(nil)

				/*
				 * Check if device has a known position.
				 */
				if position != nil {
					timestamp := position.Timestamp()
					timestampString := timestamp.String()
					latitude := position.Latitude()
					latitudeE7 := latitude.DegreesE7()
					latitudeString := latitude.String()
					longitude := position.Longitude()
					longitudeE7 := longitude.DegreesE7()
					longitudeString := longitude.String()

					/*
					 * Create sensor position.
					 */
					sensorPosition = &webSensorPositionStruct{
						Timestamp:   timestampString,
						Latitude:    latitudeString,
						LatitudeE7:  latitudeE7,
						Longitude:   longitudeString,
						LongitudeE7: longitudeE7,
					}

				}

				/*
				 * Create sensor state.
				 */
				sensorState := webSensorStateStruct{
					Id:          deviceId,
					Description: description,
					Position:    sensorPosition,
				}

				sensorStates = append(sensorStates, sensorState)
			}

		}

		mimeType, buffer := this.createJSON(sensorStates)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Render a map tile.
 */
func (this *controllerStruct) getTileHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "get-tile")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s\n", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		conf := this.config
		useMap := conf.UseMap

		/*
		 * Check if we use a map at all.
		 *
		 * (If not, this.tileUtil and this.tileServer will be nil.)
		 */
		if !useMap {
			customMsgBuf := bytes.NewBufferString("Server does not serve map tiles.")
			customMsgBytes := customMsgBuf.Bytes()
			conf := this.config
			confServer := conf.WebServer
			contentType := confServer.ErrorMime

			/*
			 * Create HTTP response.
			 */
			response = webserver.HttpResponse{
				Header: map[string]string{"Content-type": contentType},
				Body:   customMsgBytes,
			}

		} else {
			xIn := request.Params["x"]
			x64, _ := strconv.ParseUint(xIn, BASE_DECIMAL, 32)
			x := uint32(x64)
			yIn := request.Params["y"]
			y64, _ := strconv.ParseUint(yIn, BASE_DECIMAL, 32)
			y := uint32(y64)
			zIn := request.Params["z"]
			z64, _ := strconv.ParseUint(zIn, BASE_DECIMAL, 8)
			z := uint8(z64)
			tileId := tile.CreateId(z, x, y)
			tileUtil := this.tileUtil
			tileServer := this.tileServer
			t, err := tileUtil.Fetch(tileServer, tileId)

			/*
			 * Check if tile could be fetched.
			 */
			if err != nil {
				msg := err.Error()
				customMsg := fmt.Sprintf("Failed to fetch map tile: %s\n", msg)
				customMsgBuf := bytes.NewBufferString(customMsg)
				customMsgBytes := customMsgBuf.Bytes()
				confServer := conf.WebServer
				contentType := confServer.ErrorMime

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{
					Header:     map[string]string{"Content-type": contentType},
					StatusCode: http.StatusInternalServerError,
					Body:       customMsgBytes,
				}

			} else {

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{
					Header:                map[string]string{"Content-type": "image/png"},
					StatusCode:            http.StatusOK,
					ContentReadSeekCloser: t,
				}

			}

		}

	}

	return response
}

/*
 * Import activity data from CSV and add it to the database.
 */
func (this *controllerStruct) importActivityCsvHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "activity-write")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		data := request.Params["data"]
		this.activitiesLock.Lock()
		activities := this.activities
		err = activities.ImportCSV(data)

		/*
		 * Check if activity data was imported.
		 */
		if err != nil {
			msg := err.Error()
			reason := fmt.Sprintf("Failed to import activity data: %s", msg)

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  reason,
			}

		} else {
			err = this.syncActivityDB()

			/*
			 * Check if activity database was synchronized.
			 */
			if err != nil {
				msg := err.Error()
				reason := fmt.Sprintf("Failed to synchronize activity database: %s", msg)

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {

				/*
				 * Indicate success.
				 */
				wr = communication.WebResponseStruct{
					Success: true,
					Reason:  "",
				}

			}

		}

		this.activitiesLock.Unlock()
		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Import location data in CSV, GPX or GeoJSON format.
 */
func (this *controllerStruct) importGeoDataHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	migrationReport := webMigrationReportStruct{}
	perm, err := this.checkPermission(token, "geodb-write")

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		reason := fmt.Sprintf("Failed to check permission: %s", msg)

		/*
		 * Indicate failure.
		 */
		status := communication.WebResponseStruct{
			Success: false,
			Reason:  reason,
		}

		migrationReport.Status = status
	} else if !perm {

		/*
		 * Indicate failure.
		 */
		status := communication.WebResponseStruct{
			Success: false,
			Reason:  "Forbidden!",
		}

		migrationReport.Status = status
	} else {
		files := request.Files["file"]

		/*
		 * Make sure that files are not nil.
		 */
		if files == nil {

			/*
			 * Indicate failure.
			 */
			status := communication.WebResponseStruct{
				Success: false,
				Reason:  "Field 'file' not defined as a multipart field.",
			}

			migrationReport.Status = status
		} else {
			numFiles := len(files)

			/*
			 * Make sure that exactly one file is sent in request.
			 */
			if numFiles == 0 {

				/*
				 * Indicate failure.
				 */
				status := communication.WebResponseStruct{
					Success: false,
					Reason:  "No file sent in request.",
				}

				migrationReport.Status = status
			} else if numFiles != 1 {

				/*
				 * Indicate failure.
				 */
				status := communication.WebResponseStruct{
					Success: false,
					Reason:  "Multiple files sent in request.",
				}

				migrationReport.Status = status
			} else {
				target := this.locationDB
				file := files[0]
				data, err := io.ReadAll(file)

				/*
				 * Check if source file could be successfully read.
				 */
				if err != nil {

					/*
					 * Indicate failure.
					 */
					status := communication.WebResponseStruct{
						Success: false,
						Reason:  "Failed to read source file.",
					}

					migrationReport.Status = status
				} else {
					source, err := geo.Database(nil), fmt.Errorf("%s", "No source file or invalid format.")
					format := request.Params["format"]

					switch format {
					case "csv":
						source, err = geocsv.FromBytes(data)
					case "gpx":
						source, err = gpx.FromBytes(data)
					case "json":
						source, err = geojson.FromBytes(data)
					case "opengeodb":
						source, err = opengeodb.FromBytes(data)
					}

					/*
					 * Check if source file could be successfully parsed.
					 */
					if err != nil {
						msg := err.Error()
						reason := fmt.Sprintf("Failed to parse source file: %s", msg)

						/*
						 * Indicate failure.
						 */
						status := communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

						migrationReport.Status = status
					} else {
						importStrategy := int(geoutil.IMPORT_NONE)
						importStrategyValid := false
						strategy := request.Params["strategy"]

						/*
						 * Decide on import strategy.
						 */
						switch strategy {
						case "all":
							importStrategy = int(geoutil.IMPORT_ALL)
							importStrategyValid = true
						case "newer":
							importStrategy = int(geoutil.IMPORT_NEWER)
							importStrategyValid = true
						case "none":
							importStrategy = int(geoutil.IMPORT_NONE)
							importStrategyValid = true
						default:
							importStrategyValid = false
						}

						/*
						 * Check if import strategy is valid.
						 */
						if !importStrategyValid {
							reason := fmt.Sprintf("Invalid import strategy: '%s'", strategy)

							/*
							 * Indicate failure.
							 */
							status := communication.WebResponseStruct{
								Success: false,
								Reason:  reason,
							}

							migrationReport.Status = status
						} else {
							gu := geoutil.Create()
							this.locationDBLock.Lock()
							report, errMigrate := gu.Migrate(target, source, importStrategy)
							this.locationDBLock.Unlock()
							reportBefore := report.Before()
							reportBeforeLocationCount := reportBefore.LocationCount()
							reportBeforeOrdered := reportBefore.Ordered()
							reportBeforeOrderedStrict := reportBefore.OrderedStrict()
							reportBeforeTimestampEarliest := reportBefore.TimestampEarliest()
							reportBeforeTimestampEarliestTime := gu.MillisecondsToTime(reportBeforeTimestampEarliest)
							reportBeforeTimestampEarliestString := reportBeforeTimestampEarliestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportBeforeTimestampEarliest == math.MaxUint64 {
								reportBeforeTimestampEarliestString = ""
							}

							reportBeforeTimestampLatest := reportBefore.TimestampLatest()
							reportBeforeTimestampLatestTime := gu.MillisecondsToTime(reportBeforeTimestampLatest)
							reportBeforeTimestampLatestString := reportBeforeTimestampLatestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportBeforeTimestampLatest == 0 {
								reportBeforeTimestampLatestString = ""
							}

							/*
							 * Create statistics for GeoDB state before data migration.
							 */
							webStatsBefore := webDatasetStatsStruct{
								LocationCount:     reportBeforeLocationCount,
								Ordered:           reportBeforeOrdered,
								OrderedStrict:     reportBeforeOrderedStrict,
								TimestampEarliest: reportBeforeTimestampEarliestString,
								TimestampLatest:   reportBeforeTimestampLatestString,
							}

							reportSource := report.Source()
							reportSourceLocationCount := reportSource.LocationCount()
							reportSourceOrdered := reportSource.Ordered()
							reportSourceOrderedStrict := reportSource.OrderedStrict()
							reportSourceTimestampEarliest := reportSource.TimestampEarliest()
							reportSourceTimestampEarliestTime := gu.MillisecondsToTime(reportSourceTimestampEarliest)
							reportSourceTimestampEarliestString := reportSourceTimestampEarliestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportSourceTimestampEarliest == math.MaxUint64 {
								reportSourceTimestampEarliestString = ""
							}

							reportSourceTimestampLatest := reportSource.TimestampLatest()
							reportSourceTimestampLatestTime := gu.MillisecondsToTime(reportSourceTimestampLatest)
							reportSourceTimestampLatestString := reportSourceTimestampLatestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportSourceTimestampLatest == 0 {
								reportSourceTimestampLatestString = ""
							}

							/*
							 * Create statistics for GeoJSON data provided as source.
							 */
							webStatsSource := webDatasetStatsStruct{
								LocationCount:     reportSourceLocationCount,
								Ordered:           reportSourceOrdered,
								OrderedStrict:     reportSourceOrderedStrict,
								TimestampEarliest: reportSourceTimestampEarliestString,
								TimestampLatest:   reportSourceTimestampLatestString,
							}

							reportImported := report.Imported()
							reportImportedLocationCount := reportImported.LocationCount()
							reportImportedOrdered := reportImported.Ordered()
							reportImportedOrderedStrict := reportImported.OrderedStrict()
							reportImportedTimestampEarliest := reportImported.TimestampEarliest()
							reportImportedTimestampEarliestTime := gu.MillisecondsToTime(reportImportedTimestampEarliest)
							reportImportedTimestampEarliestString := reportImportedTimestampEarliestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportImportedTimestampEarliest == math.MaxUint64 {
								reportImportedTimestampEarliestString = ""
							}

							reportImportedTimestampLatest := reportImported.TimestampLatest()
							reportImportedTimestampLatestTime := gu.MillisecondsToTime(reportImportedTimestampLatest)
							reportImportedTimestampLatestString := reportImportedTimestampLatestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportImportedTimestampLatest == 0 {
								reportImportedTimestampLatestString = ""
							}

							/*
							 * Create statistics for GeoJSON data actually imported.
							 */
							webStatsImported := webDatasetStatsStruct{
								LocationCount:     reportImportedLocationCount,
								Ordered:           reportImportedOrdered,
								OrderedStrict:     reportImportedOrderedStrict,
								TimestampEarliest: reportImportedTimestampEarliestString,
								TimestampLatest:   reportImportedTimestampLatestString,
							}

							reportAfter := report.After()
							reportAfterLocationCount := reportAfter.LocationCount()
							reportAfterOrdered := reportAfter.Ordered()
							reportAfterOrderedStrict := reportAfter.OrderedStrict()
							reportAfterTimestampEarliest := reportAfter.TimestampEarliest()
							reportAfterTimestampEarliestTime := gu.MillisecondsToTime(reportAfterTimestampEarliest)
							reportAfterTimestampEarliestString := reportAfterTimestampEarliestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportAfterTimestampEarliest == math.MaxUint64 {
								reportAfterTimestampEarliestString = ""
							}

							reportAfterTimestampLatest := reportAfter.TimestampLatest()
							reportAfterTimestampLatestTime := gu.MillisecondsToTime(reportAfterTimestampLatest)
							reportAfterTimestampLatestString := reportAfterTimestampLatestTime.Format(TIMESTAMP_FORMAT)

							/*
							 * Strip default value from report.
							 */
							if reportAfterTimestampLatest == 0 {
								reportAfterTimestampLatestString = ""
							}

							/*
							 * Create statistics for GeoDB state after data migration.
							 */
							webStatsAfter := webDatasetStatsStruct{
								LocationCount:     reportAfterLocationCount,
								Ordered:           reportAfterOrdered,
								OrderedStrict:     reportAfterOrderedStrict,
								TimestampEarliest: reportAfterTimestampEarliestString,
								TimestampLatest:   reportAfterTimestampLatestString,
							}

							/*
							 * Create migration report.
							 */
							migrationReport = webMigrationReportStruct{
								Before:   webStatsBefore,
								Source:   webStatsSource,
								Imported: webStatsImported,
								After:    webStatsAfter,
							}

							/*
							 * Check if error happened during migration.
							 */
							if errMigrate != nil {
								msg := errMigrate.Error()

								/*
								 * Indicate failure.
								 */
								status := communication.WebResponseStruct{
									Success: false,
									Reason:  msg,
								}

								migrationReport.Status = status
							} else {

								/*
								 * Indicate success.
								 */
								status := communication.WebResponseStruct{
									Success: true,
									Reason:  "",
								}

								migrationReport.Status = status
							}

						}

					}

				}

			}

		}

	}

	mimeType, buffer := this.createJSON(migrationReport)

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": mimeType},
		StatusCode: http.StatusOK,
		Body:       buffer,
	}

	return response
}

/*
 * Modify entries in GeoDB location database.
 */
func (this *controllerStruct) modifyGeoDataHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	action := request.Params["action"]
	hash := request.Params["hash"]
	permClear, errClear := this.checkPermission(token, "geodb-clear")
	permWrite, errWrite := this.checkPermission(token, "geodb-write")
	report := webDatasetModificationReportStruct{}

	/*
	 * Check permissions.
	 */
	if errClear != nil {
		msg := errClear.Error()
		reason := fmt.Sprintf("Failed to check permission: %s\n", msg)

		/*
		 * Report failure.
		 */
		report.Status = communication.WebResponseStruct{
			Success: false,
			Reason:  reason,
		}

	} else if errWrite != nil {
		msg := errWrite.Error()
		reason := fmt.Sprintf("Failed to check permission: %s\n", msg)

		/*
		 * Report failure.
		 */
		report.Status = communication.WebResponseStruct{
			Success: false,
			Reason:  reason,
		}

	} else if !permWrite || ((action == "clear") && !permClear) {
		reason := "Forbidden!"

		/*
		 * Report failure.
		 */
		report.Status = communication.WebResponseStruct{
			Success: false,
			Reason:  reason,
		}

	} else {
		db := this.locationDB

		/*
		 * Make sure database exists.
		 */
		if db != nil {
			gu := geoutil.Create()
			datasetStatsBefore := webDatasetStatsStruct{}
			datasetStatsAfter := webDatasetStatsStruct{}
			this.locationDBLock.Lock()
			statsBefore, err := gu.GeoDBStats(db)

			/*
			 * Make sure that no error occured.
			 */
			if err != nil {
				msg := err.Error()
				reason := fmt.Sprintf("Error obtaining database stats: %s", msg)

				/*
				 * Report failure.
				 */
				report.Status = communication.WebResponseStruct{
					Success: false,
					Reason:  reason,
				}

			} else {
				locationCountBefore := statsBefore.LocationCount()
				orderedBefore := statsBefore.Ordered()
				orderedStrictBefore := statsBefore.OrderedStrict()
				timestampEarliestBefore := statsBefore.TimestampEarliest()
				timestampLatestBefore := statsBefore.TimestampLatest()
				timestampEarliestStringBefore := ""
				timestampLatestStringBefore := ""

				/*
				 * Check if timestamps are defined.
				 */
				if timestampEarliestBefore <= timestampLatestBefore {
					timestampEarliestTimeBefore := gu.MillisecondsToTime(timestampEarliestBefore)
					timestampEarliestStringBefore = timestampEarliestTimeBefore.Format(TIMESTAMP_FORMAT)
					timestampLatestTimeBefore := gu.MillisecondsToTime(timestampLatestBefore)
					timestampLatestStringBefore = timestampLatestTimeBefore.Format(TIMESTAMP_FORMAT)
				}

				/*
				 * Create dataset statistics.
				 */
				datasetStatsBefore = webDatasetStatsStruct{
					LocationCount:     locationCountBefore,
					Ordered:           orderedBefore,
					OrderedStrict:     orderedStrictBefore,
					TimestampEarliest: timestampEarliestStringBefore,
					TimestampLatest:   timestampLatestStringBefore,
				}

				n := uint32(0)
				err := fmt.Errorf("Unknown action: '%s'", action)
				actionDescription := "unknown action"

				/*
				 * Decide which action to carry out.
				 */
				switch action {
				case "clear":
					actionDescription = "clearing"
					hashBytes, errDecode := hex.DecodeString(hash)

					/*
					 * Check if hash value could be decoded.
					 */
					if errDecode != nil {
						msg := errDecode.Error()
						err = fmt.Errorf("Error decoding hash: %s", msg)
					} else {
						n, err = db.Clear(hashBytes)
					}

				case "deduplicate":
					actionDescription = "deduplication"
					n, err = db.Deduplicate()
				case "sort":
					actionDescription = "sorting"
					err = db.Sort()
				}

				/*
				 * Make sure that no error occured.
				 */
				if err != nil {
					msg := err.Error()
					reason := fmt.Sprintf("Error during %s: %s", actionDescription, msg)

					/*
					 * Report failure.
					 */
					report.Status = communication.WebResponseStruct{
						Success: false,
						Reason:  reason,
					}

				} else {
					statsAfter, err := gu.GeoDBStats(db)

					/*
					 * Make sure that no error occured.
					 */
					if err != nil {
						msg := err.Error()
						reason := fmt.Sprintf("Error obtaining database stats: %s", msg)

						/*
						 * Report failure.
						 */
						report.Status = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else {
						locationCountAfter := statsAfter.LocationCount()
						orderedAfter := statsAfter.Ordered()
						orderedStrictAfter := statsAfter.OrderedStrict()
						timestampEarliestAfter := statsAfter.TimestampEarliest()
						timestampLatestAfter := statsAfter.TimestampLatest()
						timestampEarliestStringAfter := ""
						timestampLatestStringAfter := ""

						/*
						* Check if timestamps are defined.
						 */
						if timestampEarliestAfter <= timestampLatestAfter {
							timestampEarliestTimeAfter := gu.MillisecondsToTime(timestampEarliestAfter)
							timestampEarliestStringAfter = timestampEarliestTimeAfter.Format(TIMESTAMP_FORMAT)
							timestampLatestTimeAfter := gu.MillisecondsToTime(timestampLatestAfter)
							timestampLatestStringAfter = timestampLatestTimeAfter.Format(TIMESTAMP_FORMAT)
						}

						/*
						* Create dataset statistics.
						 */
						datasetStatsAfter = webDatasetStatsStruct{
							LocationCount:     locationCountAfter,
							Ordered:           orderedAfter,
							OrderedStrict:     orderedStrictAfter,
							TimestampEarliest: timestampEarliestStringAfter,
							TimestampLatest:   timestampLatestStringAfter,
						}

						/*
						 * Report success.
						 */
						status := communication.WebResponseStruct{
							Success: true,
							Reason:  "",
						}

						/*
						 * Create dataset modification report.
						 */
						report = webDatasetModificationReportStruct{
							Status:  status,
							Before:  datasetStatsBefore,
							After:   datasetStatsAfter,
							Removed: n,
						}

					}

				}

			}

			this.locationDBLock.Unlock()
		}

	}

	mimeType, buffer := this.createJSON(report)

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": mimeType},
		StatusCode: http.StatusOK,
		Body:       buffer,
	}

	return response
}

/*
 * Remove activity information from database.
 */
func (this *controllerStruct) removeActivityHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "activity-write")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		revisionIn := request.Params["revision"]
		revision, err := strconv.ParseUint(revisionIn, BASE_DECIMAL, 64)

		/*
		 * Check if revision could be parsed.
		 */
		if err != nil {

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  "Failed to remove activity: Invalid revision number.",
			}

		} else {
			idIn := request.Params["id"]
			id64, err := strconv.ParseUint(idIn, BASE_DECIMAL, 32)

			/*
			 * Check if ID could be parsed.
			 */
			if err != nil {

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  "Failed to remove activity: Invalid id.",
				}

			} else {
				id := uint32(id64)
				this.activitiesLock.Lock()
				activities := this.activities
				currentRevision := activities.Revision()

				/*
				 * Make sure that revision information matches.
				 */
				if revision != currentRevision {

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  "Failed to remove activity: Activity data was changed in the meantime.",
					}

				} else {
					err := activities.Remove(id)

					/*
					 * Check if activity was removed.
					 */
					if err != nil {
						msg := err.Error()
						reason := fmt.Sprintf("Failed to remove activity: %s", msg)

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else {
						err = this.syncActivityDB()

						/*
						 * Check if activity database was synchronized.
						 */
						if err != nil {
							msg := err.Error()
							reason := fmt.Sprintf("Failed to synchronize activity database: %s", msg)

							/*
							 * Indicate failure.
							 */
							wr = communication.WebResponseStruct{
								Success: false,
								Reason:  reason,
							}

						} else {

							/*
							 * Indicate success.
							 */
							wr = communication.WebResponseStruct{
								Success: true,
								Reason:  "",
							}

						}

					}

				}

				this.activitiesLock.Unlock()
			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Replace activity information inside the database.
 */
func (this *controllerStruct) replaceActivityHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "activity-write")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		wr := communication.WebResponseStruct{}
		revisionIn := request.Params["revision"]
		revision, err := strconv.ParseUint(revisionIn, BASE_DECIMAL, 64)

		/*
		 * Check if revision could be parsed.
		 */
		if err != nil {

			/*
			 * Indicate failure.
			 */
			wr = communication.WebResponseStruct{
				Success: false,
				Reason:  "Failed to replace activity: Invalid revision number.",
			}

		} else {
			idIn := request.Params["id"]
			id64, err := strconv.ParseUint(idIn, BASE_DECIMAL, 32)

			/*
			 * Check if ID could be parsed.
			 */
			if err != nil {

				/*
				 * Indicate failure.
				 */
				wr = communication.WebResponseStruct{
					Success: false,
					Reason:  "Failed to replace activity: Invalid id.",
				}

			} else {
				id := uint32(id64)
				beginIn := request.Params["begin"]
				begin, err := filter.ParseTime(beginIn, false, false)

				/*
				 * The begin time has to be filled in correctly.
				 */
				if err != nil {
					reason := "Failed to add activity: Could not parse the begin time."

					/*
					 * Indicate failure.
					 */
					wr = communication.WebResponseStruct{
						Success: false,
						Reason:  reason,
					}

				} else {
					weightKG := request.Params["weightkg"]
					runningDurationIn := request.Params["runningduration"]
					runningDuration := time.Duration(0)
					errRunningDuration := error(nil)

					/*
					 * Parse running duration.
					 */
					if runningDurationIn != "" {
						runningDuration, errRunningDuration = time.ParseDuration(runningDurationIn)
					}

					runningDistanceKM := request.Params["runningdistancekm"]
					runningStepCountIn := request.Params["runningstepcount"]
					runningStepCount := uint64(0)
					errRunningStepCount := error(nil)

					/*
					 * Parse running step count.
					 */
					if runningStepCountIn != "" {
						runningStepCount, errRunningStepCount = strconv.ParseUint(runningStepCountIn, BASE_DECIMAL, 64)
					}

					runningEnergyKJIn := request.Params["runningenergykj"]
					runningEnergyKJ := uint64(0)
					errRunningEnergyKJ := error(nil)

					/*
					 * Parse running energy.
					 */
					if runningEnergyKJIn != "" {
						runningEnergyKJ, errRunningEnergyKJ = strconv.ParseUint(runningEnergyKJIn, BASE_DECIMAL, 64)
					}

					cyclingDurationIn := request.Params["cyclingduration"]
					cyclingDuration := time.Duration(0)
					errCyclingDuration := error(nil)

					/*
					 * Parse cycling duration.
					 */
					if cyclingDurationIn != "" {
						cyclingDuration, errCyclingDuration = time.ParseDuration(cyclingDurationIn)
					}

					cyclingDistanceKM := request.Params["cyclingdistancekm"]
					cyclingEnergyKJIn := request.Params["cyclingenergykj"]
					cyclingEnergyKJ := uint64(0)
					errCyclingEnergyKJ := error(nil)

					/*
					 * Parse cycling energy.
					 */
					if cyclingEnergyKJIn != "" {
						cyclingEnergyKJ, errCyclingEnergyKJ = strconv.ParseUint(cyclingEnergyKJIn, BASE_DECIMAL, 64)
					}

					otherEnergyKJIn := request.Params["otherenergykj"]
					otherEnergyKJ := uint64(0)
					errOtherEnergyKJ := error(nil)

					/*
					 * Parse other energy.
					 */
					if otherEnergyKJIn != "" {
						otherEnergyKJ, errOtherEnergyKJ = strconv.ParseUint(otherEnergyKJIn, BASE_DECIMAL, 64)
					}

					/*
					 * Check for parse errors.
					 */
					if errRunningDuration != nil {
						reason := "Invalid value for running duration."

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else if errRunningStepCount != nil {
						reason := "Invalid value for running step count."

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else if errRunningEnergyKJ != nil {
						reason := "Invalid value for running energy."

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else if errCyclingDuration != nil {
						reason := "Invalid value for cycling duration."

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else if errCyclingEnergyKJ != nil {
						reason := "Invalid value for cycling energy."

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else if errOtherEnergyKJ != nil {
						reason := "Invalid value for other energy."

						/*
						 * Indicate failure.
						 */
						wr = communication.WebResponseStruct{
							Success: false,
							Reason:  reason,
						}

					} else {

						/*
						 * Create activity info.
						 */
						info := meta.ActivityInfo{
							Begin:             begin,
							WeightKG:          weightKG,
							RunningDuration:   runningDuration,
							RunningDistanceKM: runningDistanceKM,
							RunningStepCount:  runningStepCount,
							RunningEnergyKJ:   runningEnergyKJ,
							CyclingDuration:   cyclingDuration,
							CyclingDistanceKM: cyclingDistanceKM,
							CyclingEnergyKJ:   cyclingEnergyKJ,
							OtherEnergyKJ:     otherEnergyKJ,
						}

						this.activitiesLock.Lock()
						activities := this.activities
						currentRevision := activities.Revision()

						/*
						 * Make sure that revision information matches.
						 */
						if revision != currentRevision {

							/*
							 * Indicate failure.
							 */
							wr = communication.WebResponseStruct{
								Success: false,
								Reason:  "Failed to replace activity: Activity data was changed in the meantime.",
							}

						} else {
							err := activities.Replace(id, &info)

							/*
							 * Check if activity was replaced.
							 */
							if err != nil {
								msg := err.Error()
								reason := fmt.Sprintf("Failed to replace activity: %s", msg)

								/*
								 * Indicate failure.
								 */
								wr = communication.WebResponseStruct{
									Success: false,
									Reason:  reason,
								}

							} else {
								err = this.syncActivityDB()

								/*
								 * Check if activity database was synchronized.
								 */
								if err != nil {
									msg := err.Error()
									reason := fmt.Sprintf("Failed to synchronize activity database: %s", msg)

									/*
									 * Indicate failure.
									 */
									wr = communication.WebResponseStruct{
										Success: false,
										Reason:  reason,
									}

								} else {

									/*
									 * Indicate success.
									 */
									wr = communication.WebResponseStruct{
										Success: true,
										Reason:  "",
									}

								}

							}

						}

					}

					this.activitiesLock.Unlock()
				}

			}

		}

		mimeType, buffer := this.createJSON(wr)

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": mimeType},
			StatusCode: http.StatusOK,
			Body:       buffer,
		}

	}

	return response
}

/*
 * Render location data into an image.
 */
func (this *controllerStruct) renderHandler(request webserver.HttpRequest) webserver.HttpResponse {
	token := request.Params["token"]
	perm, err := this.checkPermission(token, "render")
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if err != nil {
		msg := err.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		xresIn := request.Params["xres"]
		xres64, _ := strconv.ParseUint(xresIn, BASE_DECIMAL, 16)
		xres := uint32(xres64)
		xres64 = uint64(xres)
		yresIn := request.Params["yres"]
		yres64, _ := strconv.ParseUint(yresIn, BASE_DECIMAL, 16)
		yres := uint32(yres64)
		yres64 = uint64(yres)
		resolution := xres64 * yres64
		conf := this.config
		confLimits := conf.Limits
		maxAxis := confLimits.MaxAxis

		/*
		 * Ensure that resolution along X axis does not exceed limits.
		 */
		if xres > maxAxis {
			xres = maxAxis
		}

		/*
		 * Ensure that resolution along Y axis does not exceed limits.
		 */
		if yres > maxAxis {
			yres = maxAxis
		}

		maxPixels := confLimits.MaxPixels

		/*
		 * Check if overall number of pixels is within limits.
		 */
		if resolution > maxPixels {
			msg := fmt.Sprintf("Total number of pixels must not exceed %d.", maxPixels)
			msgBuf := bytes.NewBufferString(msg)
			msgBytes := msgBuf.Bytes()
			confServer := conf.WebServer
			contentType := confServer.ErrorMime

			/*
			 * Create HTTP response.
			 */
			response = webserver.HttpResponse{
				Header:     map[string]string{"Content-type": contentType},
				StatusCode: http.StatusBadRequest,
				Body:       msgBytes,
			}

		} else {
			xposIn := request.Params["xpos"]
			xpos, _ := strconv.ParseFloat(xposIn, 64)
			yposIn := request.Params["ypos"]
			ypos, _ := strconv.ParseFloat(yposIn, 64)
			zoomIn := request.Params["zoom"]
			zoom, _ := strconv.ParseUint(zoomIn, BASE_DECIMAL, 8)
			zoomFloat := float64(zoom)
			zoomExp := -0.2 * zoomFloat
			zoomFac := math.Pow(2.0, zoomExp)
			minTimeIn := request.Params["mintime"]
			minTime, _ := filter.ParseTime(minTimeIn, true, true)
			maxTimeIn := request.Params["maxtime"]
			maxTime, _ := filter.ParseTime(maxTimeIn, true, true)
			fgColor := request.Params["fgcolor"]
			spreadIn := request.Params["spread"]
			spread64, _ := strconv.ParseUint(spreadIn, BASE_DECIMAL, 8)
			spread := uint8(spread64)
			flt := filter.Filter(nil)
			minTimeIsZero := minTime.IsZero()
			maxTimeIsZero := maxTime.IsZero()

			/*
			 * Create filter if at least one of the limits is set.
			 */
			if !minTimeIsZero || !maxTimeIsZero {
				flt = filter.Time(minTime, maxTime)
			}

			mercator := projection.Mercator()
			offset := uint32(0)
			dataRead := make([]geodb.Location, LOCATION_BLOCK_SIZE)
			dataFiltered := make([]geodb.Location, LOCATION_BLOCK_SIZE)
			locationsGeographic := make([]coordinates.Geographic, LOCATION_BLOCK_SIZE)
			locationsProjected := make([]coordinates.Cartesian, LOCATION_BLOCK_SIZE)
			halfWidth := 0.5 * zoomFac
			xresFloat := float64(xres)
			yresFloat := float64(yres)
			aspectRatio := yresFloat / xresFloat
			halfHeight := aspectRatio * halfWidth
			minX := xpos - halfWidth
			maxX := xpos + halfWidth
			minY := ypos - halfHeight
			maxY := ypos + halfHeight
			scn := scene.Create(xres, yres, minX, maxX, minY, maxY)
			gu := geoutil.Create()
			locationDB := this.locationDB
			this.locationDBLock.RLock()
			numDataPoints, err := locationDB.LocationCount()

			/*
			 * Verify that we could obtain location count.
			 */
			if err != nil {
				msg := err.Error()
				fmt.Printf("Error obtaining number of locations from GeoDB database while rendering: %s\n", msg)
			} else {

				/*
				 * Check if there is still data to read.
				 */
				for offset < numDataPoints {
					numLocationsRead, errRead := locationDB.ReadLocations(offset, dataRead)

					/*
					 * Log database read errors.
					 */
					if errRead != nil {
						msg := errRead.Error()
						fmt.Printf("Error reading from GeoDB database while rendering: %s\n", msg)
					}

					currentDataRead := dataRead[0:numLocationsRead]
					numLocationsFiltered := filter.Apply(flt, currentDataRead, dataFiltered)
					currentDataFiltered := dataFiltered[0:numLocationsFiltered]

					/*
					 * Render filtered data points.
					 */
					for i, elem := range currentDataFiltered {
						latitudeE7 := elem.LatitudeE7
						latitude := gu.DegreesE7ToRadians(latitudeE7)
						longitudeE7 := elem.LongitudeE7
						longitude := gu.DegreesE7ToRadians(longitudeE7)
						locationsGeographic[i] = coordinates.CreateGeographic(longitude, latitude)
					}

					currentLocationsGeographic := locationsGeographic[0:numLocationsFiltered]
					currentLocationsProjected := locationsProjected[0:numLocationsFiltered]
					errProject := mercator.Forward(currentLocationsProjected, currentLocationsGeographic)

					/*
					 * Log projection errors.
					 */
					if errProject != nil {
						msg := errProject.Error()
						fmt.Printf("Error projecting data points while rendering: %s\n", msg)
					}

					scn.Aggregate(currentLocationsProjected)
					offset += numLocationsRead
				}

			}

			this.locationDBLock.RUnlock()
			scn.Spread(spread)
			mapping := color.DefaultMapping()

			/*
			 * Check if custom color mapping is required.
			 */
			switch fgColor {
			case "red":
				mapping = color.SimpleMapping(255, 0, 0)
			case "green":
				mapping = color.SimpleMapping(0, 255, 0)
			case "blue":
				mapping = color.SimpleMapping(0, 0, 255)
			case "yellow":
				mapping = color.SimpleMapping(255, 255, 0)
			case "cyan":
				mapping = color.SimpleMapping(0, 255, 255)
			case "magenta":
				mapping = color.SimpleMapping(255, 0, 255)
			case "gray":
				mapping = color.SimpleMapping(127, 127, 127)
			case "brightblue":
				mapping = color.SimpleMapping(127, 127, 255)
			case "white":
				mapping = color.SimpleMapping(255, 255, 255)
			}

			target, err := scn.Render(mapping)

			/*
			 * Check if image could be rendered.
			 */
			if err != nil {
				msg := err.Error()
				customMsg := fmt.Sprintf("Failed to render image: %s", msg)
				customMsgBuf := bytes.NewBufferString(customMsg)
				customMsgBytes := customMsgBuf.Bytes()
				conf := this.config
				confServer := conf.WebServer
				contentType := confServer.ErrorMime

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{
					Header:     map[string]string{"Content-type": contentType},
					StatusCode: http.StatusInternalServerError,
					Body:       customMsgBytes,
				}

			} else {

				/*
				 * Create a PNG encoder.
				 */
				encoder := png.Encoder{
					CompressionLevel: png.BestCompression,
				}

				buf := &bytes.Buffer{}
				err := encoder.Encode(buf, target)

				/*
				 * Check if image could be encoded.
				 */
				if err != nil {
					msg := err.Error()
					customMsg := fmt.Sprintf("Failed to encode image: %s\n", msg)
					customMsgBuf := bytes.NewBufferString(customMsg)
					customMsgBytes := customMsgBuf.Bytes()
					conf := this.config
					confServer := conf.WebServer
					contentType := confServer.ErrorMime

					/*
					 * Create HTTP response.
					 */
					response = webserver.HttpResponse{
						Header:     map[string]string{"Content-type": contentType},
						StatusCode: http.StatusInternalServerError,
						Body:       customMsgBytes,
					}

				} else {
					bufBytes := buf.Bytes()

					/*
					 * Create HTTP response.
					 */
					response = webserver.HttpResponse{
						Header:     map[string]string{"Content-type": "image/png"},
						StatusCode: http.StatusOK,
						Body:       bufBytes,
					}

				}

			}

		}

	}

	return response
}

/*
 * Handles submissions of coordinates from third-party applications.
 */
func (this *controllerStruct) submitCoordinatesHandler(request webserver.HttpRequest) webserver.HttpResponse {
	name := request.Params["name"]
	deviceTokenString := request.Params["devicetoken"]
	timeString := request.Params["time"]
	latitudeString := request.Params["latitude"]
	longitudeString := request.Params["longitude"]
	deviceToken, errDeviceToken := strconv.ParseUint(deviceTokenString, BASE_HEX, 64)
	um := this.userManager
	perm, errPerm := um.HasPermission(name, "geodb-write")
	tokenValid, errToken := um.HasDeviceToken(name, deviceToken)
	loc := time.UTC
	timestamp, errTimestamp := time.ParseInLocation(time.RFC3339, timeString, loc)
	latitude, errLatitude := lmath.ParseFixed32(latitudeString, DECIMAL_PLACES_COORDINATES)
	longitude, errLongitude := lmath.ParseFixed32(longitudeString, DECIMAL_PLACES_COORDINATES)
	response := webserver.HttpResponse{}

	/*
	 * Check permissions.
	 */
	if errDeviceToken != nil {
		msg := errDeviceToken.Error()
		customMsg := fmt.Sprintf("Failed to parse device token: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if errPerm != nil {
		msg := errPerm.Error()
		customMsg := fmt.Sprintf("Failed to check permission: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !perm {
		customMsgBuf := bytes.NewBufferString("Forbidden!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if errToken != nil {
		msg := errToken.Error()
		customMsg := fmt.Sprintf("Failed to validate device token: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if !tokenValid {
		customMsgBuf := bytes.NewBufferString("Invalid device token!")
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if errTimestamp != nil {
		msg := errTimestamp.Error()
		customMsg := fmt.Sprintf("Failed to parse timestamp: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if errLatitude != nil {
		msg := errLatitude.Error()
		customMsg := fmt.Sprintf("Failed to parse latitude: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else if errLongitude != nil {
		msg := errLongitude.Error()
		customMsg := fmt.Sprintf("Failed to parse longitude: %s", msg)
		customMsgBuf := bytes.NewBufferString(customMsg)
		customMsgBytes := customMsgBuf.Bytes()
		conf := this.config
		confServer := conf.WebServer
		contentType := confServer.ErrorMime

		/*
		 * Create HTTP response.
		 */
		response = webserver.HttpResponse{
			Header:     map[string]string{"Content-type": contentType},
			StatusCode: http.StatusForbidden,
			Body:       customMsgBytes,
		}

	} else {
		ts := timestamp.UnixMilli()
		ts64 := uint64(ts)

		/*
		 * Create GeoDB location.
		 */
		location := geodb.Location{
			Timestamp:   ts64,
			LatitudeE7:  latitude,
			LongitudeE7: longitude,
		}

		locationDB := this.locationDB
		this.locationDBLock.Lock()
		err := locationDB.Append(&location)
		this.locationDBLock.Unlock()

		/*
		 * Check if location could be appended.
		 */
		if err != nil {
			msg := err.Error()
			customMsg := fmt.Sprintf("Failed to append location: %s", msg)
			customMsgBuf := bytes.NewBufferString(customMsg)
			customMsgBytes := customMsgBuf.Bytes()
			conf := this.config
			confServer := conf.WebServer
			contentType := confServer.ErrorMime

			/*
			 * Create HTTP response.
			 */
			response = webserver.HttpResponse{
				Header:     map[string]string{"Content-type": contentType},
				StatusCode: http.StatusInternalServerError,
				Body:       customMsgBytes,
			}

		} else {
			positionManager := this.positionManager
			user, err := positionManager.User(name)

			/*
			 * Check if user for live position could be found.
			 */
			if err != nil {
				msg := err.Error()
				customMsg := fmt.Sprintf("Failed to update live position: %s", msg)
				customMsgBuf := bytes.NewBufferString(customMsg)
				customMsgBytes := customMsgBuf.Bytes()
				conf := this.config
				confServer := conf.WebServer
				contentType := confServer.ErrorMime

				/*
				 * Create HTTP response.
				 */
				response = webserver.HttpResponse{
					Header:     map[string]string{"Content-type": contentType},
					StatusCode: http.StatusInternalServerError,
					Body:       customMsgBytes,
				}

			} else {
				device, err := user.Device(deviceToken)

				/*
				 * Check if device for live position could be found.
				 */
				if err != nil {
					msg := err.Error()
					customMsg := fmt.Sprintf("Failed to update live position: %s", msg)
					customMsgBuf := bytes.NewBufferString(customMsg)
					customMsgBytes := customMsgBuf.Bytes()
					conf := this.config
					confServer := conf.WebServer
					contentType := confServer.ErrorMime

					/*
					 * Create HTTP response.
					 */
					response = webserver.HttpResponse{
						Header:     map[string]string{"Content-type": contentType},
						StatusCode: http.StatusInternalServerError,
						Body:       customMsgBytes,
					}

				} else {
					device.SetPosition(ts64, latitude, longitude)
					customMsgBuf := bytes.NewBufferString("OK")
					customMsgBytes := customMsgBuf.Bytes()
					conf := this.config
					confServer := conf.WebServer
					contentType := confServer.ErrorMime

					/*
					 * Create HTTP response.
					 */
					response = webserver.HttpResponse{
						Header:     map[string]string{"Content-type": contentType},
						StatusCode: http.StatusOK,
						Body:       customMsgBytes,
					}

				}

			}

		}

	}

	return response
}

/*
 * Handles CGI requests that could not be dispatched to other CGIs.
 */
func (this *controllerStruct) errorHandler(request webserver.HttpRequest) webserver.HttpResponse {
	_ = request
	conf := this.config
	confServer := conf.WebServer
	contentType := confServer.ErrorMime
	msgBuf := bytes.NewBufferString("This CGI call is not implemented.")
	msgBytes := msgBuf.Bytes()

	/*
	 * Create HTTP response.
	 */
	response := webserver.HttpResponse{
		Header:     map[string]string{"Content-type": contentType},
		StatusCode: http.StatusBadRequest,
		Body:       msgBytes,
	}

	return response
}

/*
 * Dispatch CGI requests to the corresponding CGI handlers.
 */
func (this *controllerStruct) dispatch(request webserver.HttpRequest) webserver.HttpResponse {
	cgi := request.Params["cgi"]
	response := webserver.HttpResponse{}

	/*
	 * Find the right CGI to handle the request.
	 */
	switch cgi {
	case "add-activity":
		response = this.addActivityHandler(request)
	case "admin-add-permission":
		response = this.adminAddPermissionHandler(request)
	case "admin-add-public-key":
		response = this.adminAddPublicKeyHandler(request)
	case "admin-create-user":
		response = this.adminCreateUserHandler(request)
	case "admin-create-device-token":
		response = this.adminCreateDeviceTokenHandler(request)
	case "admin-get-device-tokens":
		response = this.adminGetDeviceTokensHandler(request)
	case "admin-get-permissions":
		response = this.adminGetPermissionsHandler(request)
	case "admin-get-public-key":
		response = this.adminGetPublicKeyHandler(request)
	case "admin-get-public-keys":
		response = this.adminGetPublicKeysHandler(request)
	case "admin-get-users":
		response = this.adminGetUsersHandler(request)
	case "admin-has-device-token":
		response = this.adminHasDeviceTokenHandler(request)
	case "admin-has-permission":
		response = this.adminHasPermissionHandler(request)
	case "admin-remove-device-token":
		response = this.adminRemoveDeviceTokenHandler(request)
	case "admin-remove-password":
		response = this.adminRemovePasswordHandler(request)
	case "admin-remove-permission":
		response = this.adminRemovePermissionHandler(request)
	case "admin-remove-public-key":
		response = this.adminRemovePublicKeyHandler(request)
	case "admin-remove-user":
		response = this.adminRemoveUserHandler(request)
	case "admin-set-password":
		response = this.adminSetPasswordHandler(request)
	case "auth-logout":
		response = this.authLogoutHandler(request)
	case "auth-request":
		response = this.authRequestHandler(request)
	case "auth-response":
		response = this.authResponseHandler(request)
	case "auth-response-public-key":
		response = this.authResponsePublicKeyHandler(request)
	case "export-activity-csv":
		response = this.exportActivityCsvHandler(request)
	case "export-geodb-content":
		response = this.exportGeoDBContentHandler(request)
	case "get-activities":
		response = this.getActivitiesHandler(request)
	case "get-geodb-stats":
		response = this.getGeoDBStatsHandler(request)
	case "get-live-position":
		response = this.getLivePositionHandler(request)
	case "get-tile":
		sem := this.semTile
		this.acquire(sem)
		response = this.getTileHandler(request)
		this.release(sem)
	case "import-activity-csv":
		response = this.importActivityCsvHandler(request)
	case "import-geodata":
		response = this.importGeoDataHandler(request)
	case "modify-geodata":
		response = this.modifyGeoDataHandler(request)
	case "remove-activity":
		response = this.removeActivityHandler(request)
	case "replace-activity":
		response = this.replaceActivityHandler(request)
	case "render":
		sem := this.semRender
		this.acquire(sem)
		response = this.renderHandler(request)
		this.release(sem)
	case "submit-coordinates":
		response = this.submitCoordinatesHandler(request)
	default:
		response = this.errorHandler(request)
	}

	return response
}

/*
 * Synchronize activity database to disk.
 */
func (this *controllerStruct) syncActivityDB() error {
	errResult := error(nil)
	act := this.activities
	buf, err := act.Export()

	/*
	 * Check if export failed.
	 */
	if err != nil {
		msg := err.Error()
		errResult = fmt.Errorf("Error serializing activity database: %s", msg)
	} else {
		size := len(buf)
		size64 := uint64(size)
		this.activityDBSize.Store(size64)
		path := this.activityDBPath
		this.activitiesWriteLock.Lock()
		mode := os.ModeExclusive | (os.ModePerm & PERMISSIONS_ACTIVITYDB)
		err := os.WriteFile(path, buf, mode)
		this.activitiesWriteLock.Unlock()

		/*
		 * Check if something went wrong.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Error synchronizing activity database: %s", msg)
		}

	}

	return errResult
}

/*
 * Synchronize user database to disk.
 */
func (this *controllerStruct) syncUserDB() error {
	mgr := this.userManager
	buf, err := mgr.Export()

	/*
	 * Check if export failed.
	 */
	if err != nil {
		msg := err.Error()
		return fmt.Errorf("Error serializing user database: %s", msg)
	} else {
		size := len(buf)
		size64 := uint64(size)
		this.userDBSize.Store(size64)
		path := this.userDBPath
		mode := os.ModeExclusive | (os.ModePerm & PERMISSIONS_USERDB)
		err := os.WriteFile(path, buf, mode)

		/*
		 * Check if something went wrong
		 */
		if err != nil {
			msg := err.Error()
			return fmt.Errorf("Error synchronizing user database: %s", msg)
		} else {
			return nil
		}

	}

}

/*
 * Interpret user commands entered into shell.
 */
func (this *controllerStruct) interpret(args []string) {
	numArgs := len(args)

	/*
	 * Ensure that there is at least one argument.
	 */
	if numArgs > 0 {
		cmd := args[0]
		umgr := this.userManager

		/*
		 * Perform action based on command.
		 */
		switch cmd {
		case "add-permission":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, permission\n", cmd)
			} else {
				name := args[1]
				permission := args[2]
				err := umgr.AddPermission(name, permission)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					}

				}

			}

		case "add-public-key":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 4 {
				fmt.Printf("Command '%s' expects 3 additional arguments: name, description, path\n", cmd)
			} else {
				now := time.Now()
				creationTime := now.UTC()
				name := args[1]
				description := args[2]
				path := args[3]
				mode := os.ModeExclusive | (os.ModePerm & PERMISSIONS_USERDB)
				fd, err := os.OpenFile(path, os.O_RDONLY, mode)

				/*
				 * Check if file could be opened.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Failed to open file '%s': %s\n", path, msg)
				} else {
					data, errRead := io.ReadAll(fd)
					errClose := fd.Close()

					/*
					 * Check if file content could be read and file could be closed.
					 */
					if errRead != nil {
						msg := errRead.Error()
						fmt.Printf("Failed to read public key from file '%s': %s\n", path, msg)
					} else if errClose != nil {
						msg := errClose.Error()
						fmt.Printf("Failed to close file '%s': %s\n", path, msg)
					} else {
						err := umgr.AddPublicKey(name, creationTime, description, data)

						/*
						 * Check if something went wrong.
						 */
						if err != nil {
							msg := err.Error()
							fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
						} else {
							err = this.syncUserDB()

							/*
							 * Check if something went wrong.
							 */
							if err != nil {
								msg := err.Error()
								fmt.Printf("%s\n", msg)
							}

						}

					}

				}

			}

		case "cleanup-tiles":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 1 {
				fmt.Printf("Command '%s' expects no additional arguments.\n", cmd)
			} else {
				err := this.initializeTileDatabase()

				/*
				 * Check if tile database could be initialized.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Failed to initialize tile database: %s", msg)
				} else {
					util := this.tileUtil
					err := util.Cleanup()

					/*
					 * Check if errors occured during cleanup.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to cleanup tiles: %s\n", msg)
					}

					err = util.Close()

					/*
					 * Check if errors occured during TileDB closing.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to close tile database: %s\n", msg)
					}

				}

			}

		case "create-device-token":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, description\n", cmd)
			} else {
				now := time.Now()
				creationTime := now.UTC()
				name := args[1]
				description := args[2]
				token, err := umgr.CreateDeviceToken(name, creationTime, description)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					} else {
						value := token.Token()
						fmt.Printf("%016x\n", value)
					}

				}

			}

		case "create-user":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: name\n", cmd)
			} else {
				name := args[1]
				err := umgr.CreateUser(name)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					}

				}

			}

		case "export-tiles":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: path\n", cmd)
			} else {
				err := this.initializeTileDatabase()

				/*
				 * Check if tile database could be initialized.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Failed to initialize tile database: %s", msg)
				} else {
					path := args[1]
					mode := os.ModeExclusive | (os.ModePerm & PERMISSIONS_USERDB)
					fd, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)

					/*
					 * Check if file could be opened.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to create file '%s': %s\n", path, msg)
					} else {
						util := this.tileUtil
						creationTime := time.Now()
						err := util.Export(fd, creationTime)

						/*
						 * Check if errors occured during export.
						 */
						if err != nil {
							msg := err.Error()
							fmt.Printf("Failed to export tiles: %s\n", msg)
						}

					}

					err = fd.Close()

					/*
					 * Check if file could be closed.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to close file '%s': %s\n", path, msg)
					}

				}

			}

		case "has-device-token":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, token\n", cmd)
			} else {
				name := args[1]
				tokenString := args[2]
				token, err := strconv.ParseUint(tokenString, BASE_HEX, 64)

				/*
				 * Check if token could be parsed.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Error parsing device token: %s\n", msg)
				} else {
					result, err := umgr.HasDeviceToken(name, token)

					/*
					 * Check if presence of token could be determined.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to determine presence of token: %s\n", msg)
					} else {
						resultString := strconv.FormatBool(result)
						fmt.Printf("%s\n", resultString)
					}

				}

			}

		case "has-permission":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, permission\n", cmd)
			} else {
				name := args[1]
				permission := args[2]
				result, err := umgr.HasPermission(name, permission)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					resultString := strconv.FormatBool(result)
					fmt.Printf("%s\n", resultString)
				}

			}

		case "import-tiles":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: path\n", cmd)
			} else {
				err := this.initializeTileDatabase()

				/*
				 * Check if tile database could be initialized.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Failed to initialize tile database: %s", msg)
				} else {
					path := args[1]
					mode := os.ModeExclusive | (os.ModePerm & PERMISSIONS_USERDB)
					fd, err := os.OpenFile(path, os.O_RDONLY, mode)

					/*
					 * Check if file could be opened.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to open file '%s': %s\n", path, msg)
					} else {
						util := this.tileUtil
						err := util.Import(fd)

						/*
						 * Check if errors occured during import.
						 */
						if err != nil {
							msg := err.Error()
							fmt.Printf("Failed to import tiles: %s\n", msg)
						}

					}

					err = fd.Close()

					/*
					 * Check if file could be closed.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to close file '%s': %s\n", path, msg)
					}

				}

			}

		case "list-device-tokens":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: name\n", cmd)
			} else {
				name := args[1]
				tokens, err := umgr.DeviceTokens(name)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {

					/*
					 * List each token.
					 */
					for _, token := range tokens {
						t := token.CreationTime()
						timeString := t.Format(time.RFC3339)
						description := token.Description()
						value := token.Token()
						fmt.Printf("%016x %s %s\n", value, timeString, description)
					}

				}

			}

		case "list-public-keys":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: name\n", cmd)
			} else {
				name := args[1]
				publicKeys, err := umgr.PublicKeys(name)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					encoding := base64.StdEncoding

					/*
					 * List each public key.
					 */
					for i, publicKey := range publicKeys {
						t := publicKey.CreationTime()
						timeString := t.Format(time.RFC3339)
						description := publicKey.Description()
						representation := publicKey.Representation()
						representationString := representation.String()
						hash := publicKey.Hash()
						hashSlice := hash[:]
						hashString := encoding.EncodeToString(hashSlice)
						fmt.Printf("%d: %s [%s] %s %s\n", i, timeString, representationString, hashString, description)
					}

				}

			}

		case "list-permissions":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: name\n", cmd)
			} else {
				name := args[1]
				permissions, err := umgr.Permissions(name)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {

					/*
					 * Print each permission on a new line.
					 */
					for _, permission := range permissions {
						fmt.Printf("%s\n", permission)
					}

				}

			}

		case "list-users":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 1 {
				fmt.Printf("Command '%s' expects no additional arguments.\n", cmd)
			} else {
				users := umgr.Users()

				/*
				 * Print each user on a new line.
				 */
				for _, user := range users {
					fmt.Printf("%s\n", user)
				}

			}

		case "remote":

			/*
			 * Check number of arguments.
			 */
			if numArgs < 7 {
				fmt.Printf("Command '%s' expects at least 6 additional arguments: command, host, port, certificate, username, password_or_key_file_path, [and possibly other options]\n", cmd)
			} else {
				cfg := this.config
				webServerConfig := cfg.WebServer
				userAgent := webServerConfig.Name
				c := client.CreateController(userAgent)
				c.Interpret(args)
			}

		case "remove-device-token":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, token\n", cmd)
			} else {
				name := args[1]
				tokenString := args[2]
				token, err := strconv.ParseUint(tokenString, BASE_HEX, 64)

				/*
				 * Check if token could be parsed.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Error parsing device token: %s\n", msg)
				} else {
					err := umgr.RemoveDeviceToken(name, token)

					/*
					 * Check if device token could be removed.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to remove device token: %s\n", msg)
					} else {
						err = this.syncUserDB()

						/*
						 * Check if something went wrong.
						 */
						if err != nil {
							msg := err.Error()
							fmt.Printf("%s\n", msg)
						}

					}

				}

			}

		case "remove-password":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: name\n", cmd)
			} else {
				name := args[1]
				err := umgr.RemovePassword(name, false)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					}

				}

			}

		case "remove-permission":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, permission\n", cmd)
			} else {
				name := args[1]
				permission := args[2]
				err := umgr.RemovePermission(name, permission)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					}

				}

			}

		case "remove-public-key":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, index\n", cmd)
			} else {
				name := args[1]
				idxString := args[2]
				idx, err := strconv.ParseUint(idxString, BASE_DECIMAL, 64)

				/*
				 * Check if index could be parsed.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Error parsing index: %s\n", msg)
				} else {
					err := umgr.RemovePublicKey(name, idx, false)

					/*
					 * Check if public key could be removed.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to remove public key: %s\n", msg)
					} else {
						err = this.syncUserDB()

						/*
						 * Check if something went wrong.
						 */
						if err != nil {
							msg := err.Error()
							fmt.Printf("%s\n", msg)
						}

					}

				}

			}

		case "remove-user":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 2 {
				fmt.Printf("Command '%s' expects 1 additional argument: name\n", cmd)
			} else {
				name := args[1]
				err := umgr.RemoveUser(name, false)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					}

				}

			}

		case "set-password":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, password\n", cmd)
			} else {
				name := args[1]
				password := args[2]
				err := umgr.SetPassword(name, password)

				/*
				 * Check if something went wrong.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Command '%s' failed: %s\n", cmd, msg)
				} else {
					err = this.syncUserDB()

					/*
					 * Check if something went wrong.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("%s\n", msg)
					}

				}

			}

		case "show-public-key":

			/*
			 * Check number of arguments.
			 */
			if numArgs != 3 {
				fmt.Printf("Command '%s' expects 2 additional arguments: name, index\n", cmd)
			} else {
				name := args[1]
				idxString := args[2]
				idx, err := strconv.ParseUint(idxString, BASE_DECIMAL, 64)

				/*
				 * Check if index could be parsed.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Error parsing index: %s\n", msg)
				} else {
					publicKeys, err := umgr.PublicKeys(name)

					/*
					 * Check if public key could be removed.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Failed to retrieve public keys from user %s: %s\n", name, msg)
					} else {
						numPublicKeys := len(publicKeys)
						numPublicKeys64 := uint64(numPublicKeys)

						/*
						 * Check if the index is within range.
						 */
						if idx >= numPublicKeys64 {
							fmt.Printf("Failed to retrieve public keys #%d from user %s: Only has %d keys.\n", idx, name, numPublicKeys)
						} else {
							publicKey := publicKeys[idx]
							pemData := publicKey.ExportPEM()
							pemString := string(pemData)
							fmt.Printf("%s", pemString)
						}

					}

				}

			}

		default:
			fmt.Printf("Unknown command: %s\n", cmd)
		}

	}

}

/*
 * Runs the server and message pump.
 */
func (this *controllerStruct) runServer() {
	cfg := this.config
	serverCfg := cfg.WebServer
	server := webserver.CreateWebServer(serverCfg)
	serverName := serverCfg.Name
	prometheusPort := cfg.PrometheusPort
	prometheusServer := webserver.WebServer(nil)

	/*
	 * Create Prometheus server is port is provided.
	 */
	if prometheusPort != "" {

		/*
		 * Configuration for the Prometheus server.
		 */
		prometheusServerCfg := webserver.Config{
			Index:       "/metrics",
			Name:        serverName,
			Port:        prometheusPort,
			TLSDisabled: true,
		}

		prometheusServer = webserver.CreateWebServer(prometheusServerCfg)

		/*
		 * Check if we got a Prometheus server.
		 */
		if prometheusServer == nil {
			fmt.Printf("%s\n", "Prometheus server did not enter message loop.")
		}

		prometheusRequests := prometheusServer.RegisterCgi("/metrics")
		prometheusServer.Run()
		indexDb := this.indexDatabase
		imageDb := this.imageDatabase
		locationDb := this.locationDB
		activityDb := this.activities

		/*
		 * A worker processing Prometheus requests.
		 */
		prometheusWorker := func(requests <-chan webserver.HttpRequest) {
			sessionManager := this.sessionManager

			/*
			 * Callback returning the size of the activity database.
			 */
			callbackActivityDB := func() uint64 {
				size := this.activityDBSize.Load()
				return size
			}

			/*
			 * Callback returning the size of the user database.
			 */
			callbackUserDB := func() uint64 {
				size := this.userDBSize.Load()
				return size
			}

			/*
			 * Create gatherer for all statistics.
			 */
			gatherer := prometheus.CreateGatherer(
				sessionManager,
				indexDb,
				imageDb,
				locationDb,
				activityDb,
				callbackActivityDB,
				callbackUserDB,
				server,
			)

			/*
			 * This is the actual message pump.
			 */
			for request := range requests {
				stats := gatherer.Gather()
				serializer := stats.Serialize()
				fd := io.NopCloser(serializer)

				/*
				 * Create Prometheus HTTP response.
				 */
				response := webserver.HttpResponse{
					Header:            map[string]string{"Content-type": CONTENT_TYPE_PROMETHEUS_RESPONSE},
					StatusCode:        http.StatusOK,
					ContentReadCloser: fd,
				}

				respond := request.Respond
				respond <- response
			}

		}

		go prometheusWorker(prometheusRequests)
		fmt.Printf("Prometheus interface ready: %s://localhost:%s/\n", "http", prometheusPort)
	}

	/*
	 * Check if we got a web server.
	 */
	if server == nil {
		fmt.Printf("%s\n", "Web server did not enter message loop.")
	} else {
		requests := server.RegisterCgi("/cgi-bin/locviz")
		server.Run()
		protocol := "https"
		port := serverCfg.TLSPort
		tlsDisabled := serverCfg.TLSDisabled

		/*
		 * If TLS should be disabled, bind to HTTP port.
		 */
		if tlsDisabled {
			protocol = "http"
			port = serverCfg.Port
		}

		/*
		 * A worker processing API requests.
		 */
		worker := func(requests <-chan webserver.HttpRequest) {

			/*
			 * This is the actual message pump.
			 */
			for request := range requests {
				response := this.dispatch(request)
				respond := request.Respond
				respond <- response
			}

		}

		numCPU := runtime.NumCPU()

		/*
		 * Spawn as many workers as we have CPUs.
		 */
		for i := 0; i < numCPU; i++ {
			go worker(requests)
		}

		fmt.Printf("Web interface ready: %s://localhost:%s/\n", protocol, port)
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
		<-c
		fmt.Printf("%s\n", "Exiting ...")
		server.Shutdown()

		/*
		 * Shut down Prometheus server.
		 */
		if prometheusServer != nil {
			prometheusServer.Shutdown()
		}

		tileUtil := this.tileUtil

		/*
		 * Close tile database and wait for background eviction worker.
		 */
		if tileUtil != nil {
			err := tileUtil.Close()

			/*
			 * Check if tile database could be closed.
			 */
			if err != nil {
				msg := err.Error()
				fmt.Printf("Failed to close tile database: %s\n", msg)
			} else {
				this.tileUtil = nil
			}

		}

	}

}

/*
 * Initialize activity data.
 */
func (this *controllerStruct) initializeActivities() error {
	errResult := error(nil)
	config := this.config
	activityDBPath := config.ActivityDB
	contentActivityDB, err := os.ReadFile(activityDBPath)

	/*
	 * Check if file could be read.
	 */
	if err != nil {
		errResult = fmt.Errorf("Failed to open activity database '%s'.", activityDBPath)
	} else {
		size := len(contentActivityDB)
		size64 := uint64(size)
		this.activityDBSize.Store(size64)
		act := meta.CreateActivities()
		err = act.Import(contentActivityDB)
		this.activities = act
		this.activityDBPath = activityDBPath

		/*
		 * Check if activity data could be decoded.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Failed to import activity data: %s", msg)
		}

	}

	return errResult
}

/*
 * Initialize user database.
 */
func (this *controllerStruct) initializeUserDB() error {
	config := this.config
	userDBPath := config.UserDB
	contentUserDB, err := os.ReadFile(userDBPath)

	/*
	 * Check if file could be read.
	 */
	if err != nil {
		return fmt.Errorf("Failed to open user database '%s'.", userDBPath)
	} else {
		size := len(contentUserDB)
		size64 := uint64(size)
		this.userDBSize.Store(size64)
		r := rand.SystemPRNG()
		seed := make([]byte, rand.SEED_SIZE)
		_, err = r.Read(seed)

		/*
		 * Check if seed could be read from system.
		 */
		if err != nil {
			return fmt.Errorf("Failed to obtain entropy from system.")
		} else {
			prng, err := rand.CreatePRNG(seed)

			/*
			 * Check if PRNG could be created.
			 */
			if err != nil {
				msg := err.Error()
				return fmt.Errorf("Failed to create pseudo-random number generator: %s", msg)
			} else {
				userManager, err := user.CreateManager(prng)

				/*
				 * Check if user manager could be created.
				 */
				if err != nil {
					msg := err.Error()
					return fmt.Errorf("Failed to create user manager: %s", msg)
				} else {
					this.userManager = userManager
					this.userDBPath = userDBPath
					err := userManager.Import(contentUserDB)

					/*
					 * Check if user database could be imported.
					 */
					if err != nil {
						msg := err.Error()
						return fmt.Errorf("Failed to import user database: %s", msg)
					} else {
						expiryString := config.SessionExpiry
						expiry, _ := time.ParseDuration(expiryString)

						/*
						 * Set default session expiry of one hour.
						 */
						if expiry <= 0 {
							expiry = time.Hour
						}

						sessionManager, err := session.CreateManager(userManager, prng, expiry)

						/*
						 * Check if user manager could be created.
						 */
						if err != nil {
							msg := err.Error()
							return fmt.Errorf("Failed to create session manager: %s", msg)
						} else {
							this.sessionManager = sessionManager
							return nil
						}

					}

				}

			}

		}

	}

}

/*
 * Initialize position manager.
 */
func (this *controllerStruct) initializePositionManager() error {
	errResult := error(nil)
	manager := live.CreatePositionManager()
	userManager := this.userManager
	users := userManager.Users()

	/*
	 * Iterate over all users.
	 */
	for _, name := range users {
		manager.AddUser(name)
		user, err := manager.User(name)

		/*
		 * Check if we have a valid user.
		 */
		if err != nil {

			/*
			 * Check if this is the first error encountered.
			 */
			if errResult == nil {
				msg := err.Error()
				errResult = fmt.Errorf("Failed to retrieve user '%s': %s", name, msg)
			}

		} else {
			deviceTokens, err := userManager.DeviceTokens(name)

			/*
			 * Check if we have the device tokens.
			 */
			if err != nil {

				/*
				 * Check if this is the first error encountered.
				 */
				if errResult == nil {
					msg := err.Error()
					errResult = fmt.Errorf("Failed to retrieve device tokens for user '%s': %s", name, msg)
				}

			} else {

				/*
				 * Iterate over all device tokens.
				 */
				for _, deviceToken := range deviceTokens {
					description := deviceToken.Description()
					token := deviceToken.Token()
					user.AddDevice(token, description)
				}

			}

		}

	}

	this.positionManager = manager
	return errResult
}

/*
 * Initialize geographical database with location data.
 */
func (this *controllerStruct) initializeLocationData() error {
	config := this.config
	locationDBPath := config.LocationDB
	mode := os.ModeExclusive | (os.ModePerm & PERMISSIONS_USERDB)
	fd, err := os.OpenFile(locationDBPath, os.O_RDWR|os.O_CREATE, mode)

	/*
	 * Check if file could be opened.
	 */
	if err != nil {
		return fmt.Errorf("Failed to open location database file '%s'.", locationDBPath)
	} else {
		db, err := geodb.Create(fd)

		/*
		 * Check if database could be accessed.
		 */
		if err != nil {
			msg := err.Error()
			return fmt.Errorf("Failed to access location database: %s", msg)
		} else {
			this.locationDB = db
		}

		return nil
	}

}

/*
 * Initialize tile database.
 */
func (this *controllerStruct) initializeTileDatabase() error {
	config := this.config
	tileDB := config.TileDB
	indexDBPath := tileDB.IndexDB
	imageDBPath := tileDB.ImageDB
	useMap := config.UseMap
	errResult := error(nil)

	/*
	 * Create index and image databases if map should be used and database
	 * paths are set.
	 */
	if useMap && indexDBPath != "" && imageDBPath != "" {
		modeIndexDB := os.ModeExclusive | (os.ModePerm & PERMISSIONS_INDEXDB)
		fdIndexDB, err := os.OpenFile(indexDBPath, os.O_RDWR|os.O_CREATE, modeIndexDB)

		/*
		 * Check if file could be opened.
		 */
		if err != nil {
			msg := err.Error()
			errResult = fmt.Errorf("Failed to open file '%s': %s", indexDBPath, msg)
		} else {
			indexDB, err := tiledb.CreateIndexDatabase(fdIndexDB)

			/*
			 * Check if index database was created sucessfully.
			 */
			if err != nil {
				msg := err.Error()
				errResult = fmt.Errorf("Failed to create index database: %s", msg)
			} else {
				this.indexDatabase = indexDB
				modeImageDB := os.ModeExclusive | (os.ModePerm & PERMISSIONS_IMAGEDB)
				fdImageDb, err := os.OpenFile(imageDBPath, os.O_RDWR|os.O_CREATE, modeImageDB)

				/*
				 * Check if file could be opened
				 */
				if err != nil {
					msg := err.Error()
					errResult = fmt.Errorf("Failed to open file '%s': %s", imageDBPath, msg)
				} else {
					imageDB, err := tiledb.CreateImageDatabase(fdImageDb)

					/*
					 * Check if image database was created successfully.
					 */
					if err != nil {
						msg := err.Error()
						errResult = fmt.Errorf("Failed to create image database: %s", msg)
					} else {
						this.imageDatabase = imageDB
						evictRatio := tileDB.EvictRatio
						maxSizeBytes := tileDB.MaxSizeBytes
						minEvictZoom := tileDB.MinEvictZoom
						util := tileutil.CreateTileUtil(indexDB, imageDB, evictRatio, maxSizeBytes, minEvictZoom)
						this.tileUtil = util
					}

				}

			}

		}

	}

	return errResult
}

/*
 * Initialize tile server.
 */
func (this *controllerStruct) initializeTileServer() {
	config := this.config
	uri := config.MapServer
	useMap := config.UseMap

	/*
	 * Create OSM tile source if map should be used
	 * and cache path is set.
	 */
	if useMap {
		srv := tileserver.CreateOSMTileServer(uri)
		this.tileServer = srv
	} else {
		this.tileServer = nil
	}

}

/*
 * Initialize the controller.
 */
func (this *controllerStruct) initialize() error {
	content, err := os.ReadFile(CONFIG_PATH)

	/*
	 * Check if file could be read.
	 */
	if err != nil {
		return fmt.Errorf("Failed to open config file: '%s'", CONFIG_PATH)
	} else {
		config := configStruct{}
		err = json.Unmarshal(content, &config)
		this.config = config

		/*
		 * Check if file failed to unmarshal.
		 */
		if err != nil {
			return fmt.Errorf("Failed to decode config file: '%s'", CONFIG_PATH)
		} else {
			limits := config.Limits
			maxRenderRequests := limits.MaxRenderRequests

			/*
			 * Create render semaphore if limit is in place.
			 */
			if maxRenderRequests > 0 {
				semRender := lsync.CreateSemaphore(maxRenderRequests)
				this.semRender = semRender
			}

			maxTileRequests := limits.MaxTileRequests

			/*
			 * Create tile semaphore if limit is in place.
			 */
			if maxTileRequests > 0 {
				semTile := lsync.CreateSemaphore(maxTileRequests)
				this.semTile = semTile
			}

			err = this.initializeUserDB()

			/*
			 * Check if user database could be initialized.
			 */
			if err != nil {
				return err
			} else {
				return nil
			}

		}

	}

}

/*
 * Main routine of our controller. Performs initialization, then runs the message pump.
 */
func (this *controllerStruct) Operate(args []string) {
	err := this.initialize()

	/*
	 * Check if initialization was successful.
	 */
	if err != nil {
		msg := err.Error()
		fmt.Printf("Initialization failed: %s\n", msg)
	} else {
		numArgs := len(args)

		/*
		 * If no arguments are passed, run the server, otherwise interpret them.
		 */
		if numArgs == 0 {
			err = this.initializeLocationData()

			/*
			 * Check if location data could be loaded.
			 */
			if err != nil {
				msg := err.Error()
				fmt.Printf("Error loading location data: %s\n", msg)
			}

			err = this.initializePositionManager()

			/*
			 * Check if position manager could be initialized.
			 */
			if err != nil {
				msg := err.Error()
				fmt.Printf("Error initializing position manager: %s\n", msg)
			} else {
				this.initializeTileServer()
				err = this.initializeTileDatabase()

				/*
				* Check if tile database could be initialized.
				 */
				if err != nil {
					msg := err.Error()
					fmt.Printf("Error initializing tile database: %s\n", msg)
				} else {
					err = this.initializeActivities()

					/*
					* Check if activity data could be loaded.
					 */
					if err != nil {
						msg := err.Error()
						fmt.Printf("Error loading activity data: %s\n", msg)
					} else {
						this.runServer()
					}

				}

			}

		} else {
			this.interpret(args)
		}

	}

}

/*
 * Pre-fetch tile data from OSM.
 */
func (this *controllerStruct) Prefetch(zoomLevel uint8) {
	err := this.initialize()

	/*
	 * Check if initialization was successful.
	 */
	if err != nil {
		msg := err.Error()
		fmt.Printf("Initialization failed: %s\n", msg)
	} else {
		this.initializeTileServer()
		err = this.initializeTileDatabase()

		/*
		 * Check if tile database could be initialized.
		 */
		if err != nil {
			msg := err.Error()
			fmt.Printf("Failed to initialize tile database: %s", msg)
		} else {
			tileUtil := this.tileUtil
			tileServer := this.tileServer
			tileUtil.Prefetch(tileServer, zoomLevel)

			/*
			 * Close tile cache and wait for background eviction worker.
			 */
			if tileUtil != nil {
				errClose := tileUtil.Close()

				/*
				 * Check if tile cache could be closed cleanly.
				 */
				if errClose != nil {
					msg := errClose.Error()
					fmt.Printf("Failed to close tile cache: %s\n", msg)
				}

			}

		}

	}

}

/*
 * Creates a new controller.
 */
func CreateController() Controller {
	c := controllerStruct{}
	return &c
}
