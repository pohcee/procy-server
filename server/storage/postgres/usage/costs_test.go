package usage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/storage/postgres/pgtest"
)

// Nodes ship the new counters through ingest_usage; the stored bytes are the upkeep's alone.
func TestIngestTakesTheNewCounters(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	h := thisHour()
	w := Writer{DB: d.App}
	require.NoError(t, w.WriteUsage(ctx, []metering.Record{rec(repotest.TenantA, "k1",
		metering.Delta{Hour: h, Metric: metering.StreamBytesToUser, Value: 100},
		metering.Delta{Hour: h, Metric: metering.DesktopSeconds, Value: 60},
		metering.Delta{Hour: h, Metric: metering.RecordingTerminalSeconds, Value: 30},
		metering.Delta{Hour: h, Metric: metering.RecordingDesktopSeconds, Value: 20},
		metering.Delta{Hour: h, Metric: metering.AgentCalls, Value: 2})}))
	// rejected as a whole: a node can't report stored bytes
	require.NoError(t, w.WriteUsage(ctx, []metering.Record{rec(repotest.TenantA, "k2",
		metering.Delta{Hour: h, Metric: metering.AgentCalls, Value: 1},
		metering.Delta{Hour: h, Metric: metering.RecordingDesktopBytes, Value: 1})}))
	assert.Equal(t, map[string]int64{"a/stream_bytes_to_user": 100, "a/desktop_seconds": 60, "a/recording_terminal_seconds": 30,
		"a/recording_desktop_seconds": 20, "a/agent_calls": 2}, hourly(t, d))
}

func addRecording(t *testing.T, d *pgtest.DB, id, kind string, stored int64) {
	t.Helper()
	_, err := d.Owner.Exec(`INSERT INTO session_recordings (tenant_id, id, client_id, username, kind, started_at, seen_at,
		state, stored_bytes, data_key) VALUES ('a', $1, 'c1', 'u', $2, now(), now(), 'complete', $3, 'k')`, id, kind, stored)
	require.NoError(t, err)
}

// The upkeep takes the recordings stored, terminals and desktops apart, at each run, and keeps the day's highest value:
// a recording deleted later that day still counts for it.
func TestUpkeepRecordsRecordingsStored(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA, repotest.TenantB)
	require.NoError(t, Upkeep(ctx, d.App, Retention{Monitoring: true}))
	assert.Empty(t, hourly(t, d), "nothing stored: no row")

	addRecording(t, d, "t1", "ssh", 1000)
	addRecording(t, d, "t2", "ssh", 500)
	addRecording(t, d, "d1", metering.RecordingKindDesktop, 7000)
	require.NoError(t, Upkeep(ctx, d.App, Retention{Monitoring: true}))
	assert.Equal(t, map[string]int64{"a/recording_terminal_bytes": 1500, "a/recording_desktop_bytes": 7000}, hourly(t, d))

	_, err := d.Owner.Exec("DELETE FROM session_recordings WHERE id IN ('t1', 'd1')")
	require.NoError(t, err)
	addRecording(t, d, "t3", "ssh", 2000)
	require.NoError(t, Upkeep(ctx, d.App, Retention{Monitoring: true}))
	assert.Equal(t, map[string]int64{"a/recording_terminal_bytes": 2500, "a/recording_desktop_bytes": 7000}, hourly(t, d),
		"the day's highest values")
	var starts []bool
	require.NoError(t, d.Owner.Select(&starts, "SELECT DISTINCT hour = date_trunc('day', hour, 'UTC') FROM usage_hourly"))
	assert.Equal(t, []bool{true}, starts, "a row a day, at its start")

	// a node without [metering] doing the upkeep takes nothing
	d2 := pgtest.New(t, repotest.TenantA)
	addRecording(t, d2, "t1", "ssh", 1000)
	require.NoError(t, Upkeep(ctx, d2.App, Retention{}))
	assert.Empty(t, hourly(t, d2))
}

// Stored bytes are reported in byte-months: the sum of the daily values divided by the days of the month, never the
// month's highest value. The other metrics come out as before, in the report of an organization and in the summary.
func TestStoredBytesAreByteMonths(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	n := time.Now().UTC()
	month := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0) // rolled up, whatever today is
	days := float64(month.AddDate(0, 1, 0).Sub(month).Hours() / 24)
	const g = int64(1) << 30
	for i := range 10 { // 30 GiB on 10 days, 60 GiB on one of them: not the month's highest
		v := 30 * g
		if i == 4 {
			v = 60 * g
		}
		_, err := d.Owner.Exec(`INSERT INTO usage_daily (tenant_id, day, metric, value) VALUES
			('a', $1::date, 'recording_desktop_bytes', $2), ('a', $1::date, 'devices_peak', $3), ('a', $1::date, 'jobs_command', 1)`,
			month.AddDate(0, 0, i), v, i)
		require.NoError(t, err)
	}
	want := int64(float64(330*g)/days + 0.5)

	s := Store{DB: d.App}
	from, to, err := metering.ParseMonth(month.Format("2006-01"), n)
	require.NoError(t, err)
	rows, _, err := s.Summary(ctx, from, to)
	require.NoError(t, err)
	tt := metering.TenantTotals(rows, nil, from, to, n)["a"]
	assert.Equal(t, want, tt.RecordingDesktopByteMonths)
	assert.InDelta(t, 330/days, float64(tt.RecordingDesktopByteMonths)/float64(g), 1e-6, "GiB-months")
	assert.EqualValues(t, 9, tt.DevicesPeak, "a gauge keeps its highest value")
	assert.EqualValues(t, 10, tt.JobsRun, "counters add up")

	for _, gran := range []string{"month", "day"} {
		q, err := metering.ParseQuery(from.Format("2006-01-02"), to.Format("2006-01-02"), gran, n)
		require.NoError(t, err)
		data, err := s.Usage(ctx, repotest.TenantA, q)
		require.NoError(t, err)
		r := metering.BuildReport(q, data, n)
		assert.InDelta(t, want, r.Totals.RecordingDesktopByteMonths, 10, gran) // rounded per day
		assert.EqualValues(t, 9, r.Totals.DevicesPeak, gran)
		assert.EqualValues(t, 10, r.Totals.JobsRun, gran)
	}
}
