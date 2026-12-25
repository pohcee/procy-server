package copy

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
)

var t0 = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

// versions of a file: content id → size, crc
func ver(id int) (int64, uint32) { return int64(100 + id), uint32(1000 + id) } //nolint:gosec // small

// view builds a fileView: l, i, r are content ids (0 = absent); lt/rt modification times as offsets in seconds.
func view(l, i, r int, lt, rt int) *fileView {
	v := &fileView{}
	if i != 0 {
		size, crc := ver(i)
		v.HasI, v.I = true, record{Size: size, MTime: t0.UnixNano(), CRC: crc, Gen: int64(i)}
	}
	if l != 0 {
		size, crc := ver(l)
		v.L = side{Exists: true, Size: size, MTime: t0.Add(time.Duration(lt) * time.Second)}
		v.crc = func() (uint32, error) { return crc, nil }
	}
	if r != 0 {
		size, crc := ver(r)
		v.R = side{Exists: true, Size: size, CRC: crc, HasCRC: true, Gen: int64(r), MTime: t0.Add(time.Duration(rt) * time.Second)}
	}
	return v
}

func TestTwoWayTable(t *testing.T) {
	both := mode{direction: storage.BothWays, conflicts: storage.ConflictKeepBoth}
	for _, c := range []struct {
		name    string
		l, i, r int
		lt, rt  int
		want    opKind
	}{
		{"unchanged", 1, 1, 1, 0, 0, opNone},
		{"device changed, bucket unchanged: upload", 2, 1, 1, 5, 0, opUpload},
		{"device unchanged, bucket changed: download", 1, 1, 2, 0, 5, opDownload},
		{"both changed to the same content: record", 2, 1, 2, 5, 5, opRecord},
		{"both changed differently: conflict", 2, 1, 3, 5, 5, opConflict},
		{"device deleted, bucket unchanged: delete in bucket", 0, 1, 1, 0, 0, opDeleteRemote},
		{"device unchanged, bucket deleted: delete on device", 1, 1, 0, 0, 0, opDeleteLocal},
		{"device deleted, bucket changed: download", 0, 1, 2, 0, 5, opDownload},
		{"device changed, bucket deleted: upload", 2, 1, 0, 5, 0, opUpload},
		{"new on both, different: conflict", 1, 0, 2, 0, 0, opConflict},
		{"new on both, same: record", 1, 0, 1, 0, 0, opRecord},
		{"new on the device: upload", 1, 0, 0, 0, 0, opUpload},
		{"new in the bucket: download", 0, 0, 1, 0, 0, opDownload},
		{"deleted on both: drop", 0, 1, 0, 0, 0, opDrop},
		{"touched on the device, same content: record", 1, 1, 1, 7, 0, opRecord},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := decideFile(both, view(c.l, c.i, c.r, c.lt, c.rt))
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestConflictPolicies(t *testing.T) {
	for policy, want := range map[string][2]opKind{ // [device newer, bucket newer]
		storage.ConflictKeepBoth:   {opConflict, opConflict},
		storage.ConflictNewer:      {opUpload, opDownload},
		storage.ConflictDeviceWins: {opUpload, opUpload},
		storage.ConflictBucketWins: {opDownload, opDownload},
	} {
		m := mode{direction: storage.BothWays, conflicts: policy}
		got, err := decideFile(m, view(2, 1, 3, 60, 30))
		require.NoError(t, err)
		assert.Equal(t, want[0], got, policy)
		got, err = decideFile(m, view(2, 1, 3, 30, 60))
		require.NoError(t, err)
		assert.Equal(t, want[1], got, policy)
		got, err = decideFile(m, view(2, 0, 3, 30, 60))
		require.NoError(t, err)
		assert.Equal(t, want[1], got, policy+" (both new)")
	}
}

func TestOneWayTable(t *testing.T) {
	for _, c := range []struct {
		dir     string
		mirror  bool
		l, i, r int
		want    opKind
	}{
		{storage.Upload, false, 1, 0, 0, opUpload},
		{storage.Upload, false, 1, 1, 1, opNone},
		{storage.Upload, false, 2, 1, 1, opUpload},
		{storage.Upload, false, 1, 1, 2, opUpload}, // the bucket was changed: the device's version goes back
		{storage.Upload, false, 1, 0, 1, opRecord},
		{storage.Upload, false, 0, 1, 1, opDrop},
		{storage.Upload, true, 0, 1, 1, opDeleteRemote},
		{storage.Upload, true, 0, 0, 1, opNone}, // never copied by this copy: left alone
		{storage.Upload, true, 0, 0, 2, opNone},
		{storage.Upload, false, 0, 0, 1, opNone},
		{storage.Upload, true, 0, 1, 0, opDrop},
		{storage.Download, false, 0, 0, 1, opDownload},
		{storage.Download, false, 1, 1, 2, opDownload},
		{storage.Download, false, 2, 1, 1, opDownload},
		{storage.Download, false, 1, 1, 0, opDrop},
		{storage.Download, true, 1, 1, 0, opDeleteLocal},
		{storage.Download, true, 1, 0, 0, opNone},        // the device's own file: left alone
		{storage.Download, true, 2, 1, 0, opDeleteLocal}, // recorded, changed since: still the copy's path
		{storage.Download, false, 1, 0, 0, opNone},
		{storage.Download, false, 1, 1, 1, opNone},
	} {
		got, err := decideFile(mode{direction: c.dir, mirror: c.mirror}, view(c.l, c.i, c.r, 0, 0))
		require.NoError(t, err)
		assert.Equal(t, c.want, got, fmt.Sprintf("%+v", c))
	}
}

func TestNeedsCRC(t *testing.T) {
	assert.False(t, view(1, 1, 1, 0, 0).needsCRC(), "unchanged size and time: trusted")
	assert.True(t, view(1, 1, 1, 5, 0).needsCRC(), "touched")
	assert.False(t, view(2, 1, 1, 5, 0).needsCRC(), "other size: changed for sure")
	assert.True(t, view(1, 0, 1, 0, 0).needsCRC(), "same size as the object")
	assert.False(t, view(1, 0, 0, 0, 0).needsCRC())
}

func TestDirs(t *testing.T) {
	up := mode{direction: storage.Upload}
	upMirror := mode{direction: storage.Upload, mirror: true}
	down := mode{direction: storage.Download}
	downMirror := mode{direction: storage.Download, mirror: true}
	both := mode{direction: storage.BothWays}
	for _, c := range []struct {
		m    mode
		v    dirView
		want opKind
	}{
		{up, dirView{D: true, Empty: true}, opPlaceholder},
		{up, dirView{D: true}, opNone},
		{up, dirView{D: true, R: true}, opRecord},
		{up, dirView{D: true, R: true, HasI: true}, opNone},
		{up, dirView{R: true, P: 3}, opNone},
		{upMirror, dirView{R: true, P: 3, HasI: true}, opDeletePlaceholder},
		{upMirror, dirView{R: true, HasI: true}, opDrop},
		{down, dirView{R: true}, opMkdir},
		{down, dirView{D: true, HasI: true}, opDrop},
		{downMirror, dirView{D: true, HasI: true}, opRmdir},
		{downMirror, dirView{D: true}, opNone},
		{upMirror, dirView{R: true, P: 3}, opNone},
		{both, dirView{D: true, HasI: true}, opRmdir},
		{both, dirView{D: true, HasI: true, Empty: true, IGen: 4}, opRmdir},
		{both, dirView{D: true, HasI: true, Empty: true}, opPlaceholder},
		{both, dirView{D: true, Empty: true}, opPlaceholder},
		{both, dirView{R: true, P: 2, HasI: true}, opDeletePlaceholder},
		{both, dirView{R: true, HasI: true}, opDrop},
		{both, dirView{R: true}, opMkdir},
		{both, dirView{HasI: true}, opDrop},
	} {
		assert.Equal(t, c.want, decideDir(c.m, c.v), fmt.Sprintf("%+v", c))
	}
}
