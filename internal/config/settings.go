package config

import (
	"fmt"

	"github.com/DIMO-Network/clickhouse-infra/pkg/connect/config"
	"github.com/DIMO-Network/telemetry-api/internal/httpmw"
	"github.com/ethereum/go-ethereum/common"
)

// Settings contains the application config.
type Settings struct {
	LogLevel                  string          `yaml:"LOG_LEVEL"`
	Port                      int             `yaml:"PORT"`
	MonPort                   int             `yaml:"MON_PORT"`
	EnablePprof               bool            `yaml:"ENABLE_PPROF"`
	Clickhouse                config.Settings `yaml:",inline"`
	TokenExchangeJWTKeySetURL string          `yaml:"TOKEN_EXCHANGE_JWK_KEY_SET_URL"`
	TokenExchangeIssuer       string          `yaml:"TOKEN_EXCHANGE_ISSUER_URL"`
	VehicleNFTAddress         common.Address  `yaml:"VEHICLE_NFT_ADDRESS"`
	MaxRequestDuration        string          `yaml:"MAX_REQUEST_DURATION"`
	ChainID                   uint64          `yaml:"DIMO_REGISTRY_CHAIN_ID"`
	FetchAPIGRPCEndpoint      string          `yaml:"FETCH_API_GRPC_ENDPOINT"`
	CreditTrackerEndpoint     string          `yaml:"CREDIT_TRACKER_ENDPOINT"`
	StorageNodeDevLicense     common.Address  `yaml:"STORAGE_NODE_DEV_LICENSE"`
	VINDataVersion            string          `yaml:"VIN_DATA_VERSION"`
	// RecordedDevelopers is a comma-separated list of developer license
	// addresses whose queries are logged in full for later replay.
	RecordedDevelopers string `yaml:"RECORDED_DEVELOPERS"`
	// SubjectRateLimitPerSecond is the per-pod request rate allowed to one
	// authenticated token subject (the developer license) on /query and on
	// /mcp, each counted separately. Empty means the default; 0 turns the
	// limit off. Kept as a string so "unset" and "0" stay distinct.
	SubjectRateLimitPerSecond string `yaml:"SUBJECT_RATE_LIMIT_PER_SECOND"`
	// SubjectRateLimitBurst is the burst on top of SubjectRateLimitPerSecond.
	// Empty means the default; 0 derives it as 2x the rate.
	SubjectRateLimitBurst string `yaml:"SUBJECT_RATE_LIMIT_BURST"`
	// MaxSignalBuckets caps the number of time buckets one signals query may
	// ask for: (to - from) / interval. Unset or 0 means
	// DefaultMaxSignalBuckets.
	MaxSignalBuckets int64 `yaml:"MAX_SIGNAL_BUCKETS"`
	// MaxSignalDataPoints caps the rows one signals query may read from
	// ClickHouse (one row per time bucket per requested aggregation that has
	// data). It bounds memory while rows stream in. Unset or 0 means
	// DefaultMaxSignalDataPoints.
	MaxSignalDataPoints int `yaml:"MAX_SIGNAL_DATA_POINTS"`
	// MaxSignalResponseBytes caps the estimated JSON size of one signals
	// response. Unset or 0 means DefaultMaxSignalResponseBytes.
	MaxSignalResponseBytes int `yaml:"MAX_SIGNAL_RESPONSE_BYTES"`
	// MaxEvents caps the events one operation may read, shared by all of its
	// events fields. Unset or 0 means DefaultMaxEvents.
	MaxEvents int `yaml:"MAX_EVENTS"`
}

const (
	// DefaultSubjectRateLimitPerSecond is the per-pod, per-subject rate used
	// when SUBJECT_RATE_LIMIT_PER_SECOND is unset.
	DefaultSubjectRateLimitPerSecond = 50
	// DefaultSubjectRateLimitBurst is the per-pod, per-subject burst used
	// when SUBJECT_RATE_LIMIT_BURST is unset.
	DefaultSubjectRateLimitBurst = 150
	// DefaultMaxSignalBuckets is the signals bucket cap used when
	// MAX_SIGNAL_BUCKETS is unset. 1h over 30 days is 720 buckets and 1s over
	// an hour is 3,600; queries far past this are what OOM-killed the pods.
	DefaultMaxSignalBuckets = 10_000
	// DefaultMaxSignalDataPoints is the row cap used when
	// MAX_SIGNAL_DATA_POINTS is unset. A row of a signals response is 30-150
	// bytes of JSON, so 300k rows is already about 10 MB for most queries;
	// the response size cap below is the limit callers normally hit.
	DefaultMaxSignalDataPoints = 300_000
	// DefaultMaxSignalResponseBytes is the signals response size cap used
	// when MAX_SIGNAL_RESPONSE_BYTES is unset: 10 MB of JSON. Bulk exports
	// belong on the Fetch API.
	DefaultMaxSignalResponseBytes = 10_000_000
	// DefaultMaxEvents is the events row cap used when MAX_EVENTS is unset.
	DefaultMaxEvents = 10_000
)

// SignalBucketLimit returns the effective cap on buckets per signals query.
func (s Settings) SignalBucketLimit() int64 {
	if s.MaxSignalBuckets <= 0 {
		return DefaultMaxSignalBuckets
	}
	return s.MaxSignalBuckets
}

// SignalDataPointLimit returns the effective cap on rows per signals query.
func (s Settings) SignalDataPointLimit() int {
	if s.MaxSignalDataPoints <= 0 {
		return DefaultMaxSignalDataPoints
	}
	return s.MaxSignalDataPoints
}

// SignalResponseByteLimit returns the effective cap on the estimated JSON
// size of one signals response.
func (s Settings) SignalResponseByteLimit() int {
	if s.MaxSignalResponseBytes <= 0 {
		return DefaultMaxSignalResponseBytes
	}
	return s.MaxSignalResponseBytes
}

// EventLimit returns the effective cap on events read per operation.
func (s Settings) EventLimit() int {
	if s.MaxEvents <= 0 {
		return DefaultMaxEvents
	}
	return s.MaxEvents
}

// SubjectRateLimit returns the validated per-subject requests-per-second and
// burst. A rate of 0 means the limit is off. Negative or malformed values are
// an error.
func (s Settings) SubjectRateLimit() (float64, int, error) {
	rps, burst, err := httpmw.ParseRateLimit(s.SubjectRateLimitPerSecond, s.SubjectRateLimitBurst,
		DefaultSubjectRateLimitPerSecond, DefaultSubjectRateLimitBurst)
	if err != nil {
		return 0, 0, fmt.Errorf("SUBJECT_RATE_LIMIT_PER_SECOND/SUBJECT_RATE_LIMIT_BURST: %w", err)
	}
	return rps, burst, nil
}
