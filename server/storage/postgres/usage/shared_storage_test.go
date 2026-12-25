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

// Procy storage meters through ingest_usage (migration 2630): the bytes stored as a gauge at the day's start (the
// day's highest value), downloads and requests as counters; a key is added once. Stored bytes come out in
// byte-months.
func TestIngestTakesSharedStorage(t *testing.T) {
	d := pgtest.New(t, repotest.TenantA)
	w := Writer{DB: d.App}
	day, h := today(), thisHour()
	require.NoError(t, w.WriteUsage(ctx, []metering.Record{
		{Tenant: repotest.TenantA, Key: "procy-storage-bytes:a:1", Deltas: []metering.Delta{{Hour: day, Metric: metering.SharedStorageBytes, Value: 5 << 30}}},
		{Tenant: repotest.TenantA, Key: "procy-storage-bytes:a:2", Deltas: []metering.Delta{{Hour: day, Metric: metering.SharedStorageBytes, Value: 3 << 30}}},
		{Tenant: repotest.TenantA, Key: "procy-storage-log:x:a", Deltas: []metering.Delta{
			{Hour: h, Metric: metering.SharedStorageDownloadBytes, Value: 1000},
			{Hour: h, Metric: metering.SharedStorageRequests, Value: 7}}},
	}))
	// the same log again: counted once
	require.NoError(t, w.WriteUsage(ctx, []metering.Record{{Tenant: repotest.TenantA, Key: "procy-storage-log:x:a", Deltas: []metering.Delta{
		{Hour: h, Metric: metering.SharedStorageRequests, Value: 7}}}}))
	got := hourly(t, d)
	assert.Equal(t, int64(5<<30), got["a/shared_storage_bytes"], "the day's highest")
	assert.Equal(t, int64(1000), got["a/shared_storage_download_bytes"])
	assert.Equal(t, int64(7), got["a/shared_storage_requests"])

	n := time.Now().UTC()
	q, err := metering.ParseQuery(day.Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02"), "day", n)
	require.NoError(t, err)
	data, err := Store{DB: d.App}.Usage(ctx, repotest.TenantA, q)
	require.NoError(t, err)
	r := metering.BuildReport(q, data, n)
	days := float64(time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1).Day())
	assert.InDelta(t, float64(5<<30)/days, float64(r.Totals.SharedStorageByteMonths), 2)
	assert.EqualValues(t, 1000, r.Totals.SharedStorageDownloadBytes)
	assert.EqualValues(t, 7, r.Totals.SharedStorageRequests)
}
