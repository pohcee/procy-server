package chconfig

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chshare "github.com/pohcee/procy-server/share"
)

func TestMeteringNeedsPostgres(t *testing.T) {
	err := validate(&Config{Server: defaultValidMinServerConfig, Metering: MeteringConfig{Enabled: true}})
	assert.ErrorContains(t, err, `[metering] needs [storage] backend = "postgres"`)
	err = validate(&Config{Server: defaultValidMinServerConfig, Metering: MeteringConfig{FlushInterval: time.Minute}})
	assert.ErrorContains(t, err, "enabled is false")
}

func TestMeteringDefaultsAndBounds(t *testing.T) {
	c := postgresConfig()
	c.Metering = MeteringConfig{Enabled: true}
	require.NoError(t, validate(c))
	assert.Equal(t, DefaultMeteringFlushInterval, c.Metering.FlushInterval)

	for _, m := range []MeteringConfig{
		{Enabled: true, FlushInterval: time.Second},
		{Enabled: true, FlushInterval: time.Hour},
		{Enabled: true, HourlyRetention: 24 * time.Hour},
		{Enabled: true, DailyRetention: -time.Hour},
		{Enabled: true, DailyRetention: 30 * 24 * time.Hour}, // shorter than the default 90 days of hours
	} {
		c := postgresConfig()
		c.Metering = m
		assert.Error(t, validate(c), "%+v", m)
	}
}

func TestMeteringCostRates(t *testing.T) {
	rate := func(v float64) *float64 { return &v }
	c := postgresConfig()
	c.Metering = MeteringConfig{Enabled: true}
	require.NoError(t, validate(c))
	egress, database, object := c.MeteringRates()
	assert.Nil(t, egress, "no rate: no estimate")
	assert.Nil(t, database)
	assert.Nil(t, object)

	c = postgresConfig()
	c.Metering = MeteringConfig{Enabled: true, EgressCostPerGiB: rate(0), DatabaseCostPerGiBMonth: rate(0.17),
		ObjectCostPerGiBMonth: rate(0.02), FixedMonthlyCosts: map[string]float64{"servers": 26, "load balancer": 18.5}}
	require.NoError(t, validate(c))
	egress, database, object = c.MeteringRates()
	assert.Equal(t, rate(0), egress, "0 is a rate (free egress), not unset")
	assert.Equal(t, rate(0.17), database)
	assert.Equal(t, rate(0.02), object)

	// [billing] egress_cost_per_gib is the fallback, [metering]'s wins
	c.Billing = BillingConfig{Enabled: true, EgressCostPerGiB: 0.13}
	c.Metering.EgressCostPerGiB = nil
	egress, _, _ = c.MeteringRates()
	assert.Equal(t, rate(0.13), egress)
	c.Metering.EgressCostPerGiB = rate(0.08)
	egress, _, _ = c.MeteringRates()
	assert.Equal(t, rate(0.08), egress)

	many := map[string]float64{}
	for i := range 21 {
		many[fmt.Sprintf("n%d", i)] = 1
	}
	for _, m := range []MeteringConfig{
		{Enabled: true, EgressCostPerGiB: rate(-0.1)},
		{Enabled: true, DatabaseCostPerGiBMonth: rate(math.NaN())},
		{Enabled: true, ObjectCostPerGiBMonth: rate(math.Inf(1))},
		{Enabled: true, EgressCostPerGiB: rate(5000)},
		{Enabled: true, FixedMonthlyCosts: map[string]float64{"servers": -1}},
		{Enabled: true, FixedMonthlyCosts: map[string]float64{"=cmd()": 1}},
		{Enabled: true, FixedMonthlyCosts: map[string]float64{"": 1}},
		{Enabled: true, FixedMonthlyCosts: many},
		{EgressCostPerGiB: rate(0.1)}, // not enabled
		{FixedMonthlyCosts: map[string]float64{"servers": 1}},
	} {
		c := postgresConfig()
		c.Metering = m
		assert.Error(t, validate(c), "%+v", m)
	}
}

func TestMeteringCostRatesFromTOML(t *testing.T) {
	v := viper.New()
	v.SetConfigType("toml")
	cfg := &Config{}
	require.NoError(t, chshare.DecodeViperConfig(v, cfg, strings.NewReader(`
[metering]
  enabled = true
  egress_cost_per_gib = 0.12
  object_cost_per_gib_month = 0
  [metering.fixed_monthly_costs]
    servers = 26.0
    load_balancer = 18
`)))
	require.NotNil(t, cfg.Metering.EgressCostPerGiB)
	assert.Equal(t, 0.12, *cfg.Metering.EgressCostPerGiB)
	assert.Nil(t, cfg.Metering.DatabaseCostPerGiBMonth, "absent stays unset")
	require.NotNil(t, cfg.Metering.ObjectCostPerGiBMonth)
	assert.Zero(t, *cfg.Metering.ObjectCostPerGiBMonth)
	assert.Equal(t, map[string]float64{"servers": 26, "load_balancer": 18}, cfg.Metering.FixedMonthlyCosts)
}
