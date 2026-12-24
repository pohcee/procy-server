package chconfig

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"
)

// Metering defaults and bounds.
const (
	DefaultMeteringFlushInterval = time.Minute
	minMeteringFlushInterval     = 5 * time.Second
	maxMeteringFlushInterval     = 30 * time.Minute
	minUsageHourlyRetention      = 10 * 24 * time.Hour
)

// MeteringConfig is the [metering] section: counting what each organization uses (tunnel and upload bytes, API
// bytes, jobs, connected devices) per hour. Postgres only; absent (off) by default.
type MeteringConfig struct {
	Enabled bool `mapstructure:"enabled"`
	// FlushInterval is how often each process writes its counts (default 1 minute).
	FlushInterval time.Duration `mapstructure:"flush_interval"`
	// HourlyRetention is how long the hourly usage (and the per-device daily transfer) is kept (default 90 days,
	// at least 10).
	HourlyRetention time.Duration `mapstructure:"hourly_retention"`
	// DailyRetention is how long the daily usage and the device-days are kept (default 25 months).
	DailyRetention time.Duration `mapstructure:"daily_retention"`

	// The rates of the operators' cost estimates (USD), on the operator usage page only: nothing is billed with them
	// and organizations never see them. Unset: no estimate for that part (never a cost of 0).
	// EgressCostPerGiB defaults to [billing] egress_cost_per_gib.
	EgressCostPerGiB        *float64 `mapstructure:"egress_cost_per_gib"`
	DatabaseCostPerGiBMonth *float64 `mapstructure:"database_cost_per_gib_month"`
	ObjectCostPerGiBMonth   *float64 `mapstructure:"object_cost_per_gib_month"`
	// FixedMonthlyCosts are costs per month that no organization causes alone (servers, database, load balancer), by
	// name. Shown apart, never spread over organizations.
	FixedMonthlyCosts map[string]float64 `mapstructure:"fixed_monthly_costs"`
}

// Bounds of the cost settings.
const (
	maxCostRate       = 1000.0
	maxFixedCosts     = 20
	maxFixedCostName  = 40
	maxFixedCostValue = 10_000_000.0
)

var fixedCostName = regexp.MustCompile(`^[a-z0-9][a-z0-9_ .-]*$`)

// MeteringRates are the cost rates of the estimates: the [metering] ones, the egress one of [billing] when [metering] has none.
func (c *Config) MeteringRates() (egress, database, object *float64) {
	egress = c.Metering.EgressCostPerGiB
	if egress == nil && c.Billing.Enabled && c.Billing.EgressCostPerGiB > 0 {
		v := c.Billing.EgressCostPerGiB
		egress = &v
	}
	return egress, c.Metering.DatabaseCostPerGiBMonth, c.Metering.ObjectCostPerGiBMonth
}

func (m *MeteringConfig) validateCosts() error {
	for name, v := range map[string]*float64{"egress_cost_per_gib": m.EgressCostPerGiB,
		"database_cost_per_gib_month": m.DatabaseCostPerGiBMonth, "object_cost_per_gib_month": m.ObjectCostPerGiBMonth} {
		if v != nil && (math.IsNaN(*v) || *v < 0 || *v > maxCostRate) {
			return fmt.Errorf("[metering] %s must be between 0 and %g (USD), it is %g", name, maxCostRate, *v)
		}
	}
	if len(m.FixedMonthlyCosts) > maxFixedCosts {
		return fmt.Errorf("[metering] fixed_monthly_costs has %d entries, at most %d are allowed", len(m.FixedMonthlyCosts), maxFixedCosts)
	}
	for name, v := range m.FixedMonthlyCosts {
		if len(name) > maxFixedCostName || !fixedCostName.MatchString(name) {
			return fmt.Errorf("[metering] fixed_monthly_costs: %q is not a name: use up to %d lower-case letters, digits, spaces, '.', '_' or '-'", name, maxFixedCostName)
		}
		if math.IsNaN(v) || v < 0 || v > maxFixedCostValue {
			return fmt.Errorf("[metering] fixed_monthly_costs: %s must be between 0 and %g (USD a month), it is %g", name, maxFixedCostValue, v)
		}
	}
	return nil
}

func (c *Config) parseAndValidateMetering() error {
	m := &c.Metering
	if !m.Enabled {
		if m.FlushInterval != 0 || m.HourlyRetention != 0 || m.DailyRetention != 0 || m.EgressCostPerGiB != nil ||
			m.DatabaseCostPerGiBMonth != nil || m.ObjectCostPerGiBMonth != nil || len(m.FixedMonthlyCosts) > 0 {
			return errors.New("[metering] settings are given but enabled is false")
		}
		return nil
	}
	if !c.Storage.IsPostgres() {
		return errors.New(`[metering] needs [storage] backend = "postgres"`)
	}
	switch {
	case m.FlushInterval == 0:
		m.FlushInterval = DefaultMeteringFlushInterval
	case m.FlushInterval < minMeteringFlushInterval || m.FlushInterval > maxMeteringFlushInterval:
		return fmt.Errorf("[metering] flush_interval must be between %s and %s, it is %s", minMeteringFlushInterval, maxMeteringFlushInterval, m.FlushInterval)
	}
	if m.HourlyRetention < 0 || (m.HourlyRetention > 0 && m.HourlyRetention < minUsageHourlyRetention) {
		return fmt.Errorf("[metering] hourly_retention must be at least %s (hours are rolled up into days for 9 days), it is %s", minUsageHourlyRetention, m.HourlyRetention)
	}
	if m.DailyRetention < 0 {
		return fmt.Errorf("[metering] daily_retention must not be negative")
	}
	hourly := m.HourlyRetention
	if hourly == 0 {
		hourly = 90 * 24 * time.Hour
	}
	if m.DailyRetention > 0 && m.DailyRetention < hourly {
		return fmt.Errorf("[metering] daily_retention (%s) must be at least hourly_retention (%s)", m.DailyRetention, hourly)
	}
	return m.validateCosts()
}
