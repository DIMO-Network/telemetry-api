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
}

const (
	// DefaultSubjectRateLimitPerSecond is the per-pod, per-subject rate used
	// when SUBJECT_RATE_LIMIT_PER_SECOND is unset.
	DefaultSubjectRateLimitPerSecond = 50
	// DefaultSubjectRateLimitBurst is the per-pod, per-subject burst used
	// when SUBJECT_RATE_LIMIT_BURST is unset.
	DefaultSubjectRateLimitBurst = 150
)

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
