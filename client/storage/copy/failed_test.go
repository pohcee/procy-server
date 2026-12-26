package copy

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// Uploads that Google refuses (403: a token that may not write) count no uploaded bytes, and the run ends in
// StateError with how many files failed, not up_to_date; the files are listed in Errors. Once uploads work again
// the copy is up to date and counts each object it stored once.
func TestRefusedUploadsAreAnErrorAndNotCounted(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a.txt", "alpha")
	v.write("b.txt", "beta")
	big := strings.Repeat("0123456789abcdef", (300<<10)/16) // over e.small: a resumable upload
	v.write("big.bin", big)
	v.fake.Fail(gcstest.OpPut, 2, http.StatusForbidden)
	v.fake.Fail(gcstest.OpChunk, 1, http.StatusForbidden)

	err := v.run()
	require.Error(t, err)
	var ff *FilesFailedError
	require.ErrorAs(t, err, &ff)
	assert.EqualValues(t, 3, ff.N)
	st := v.e.Status()
	assert.Equal(t, storage.StateError, st.State, "%+v", st)
	assert.True(t, strings.HasPrefix(st.Message, "3 files failed: "), st.Message)
	assert.Contains(t, st.Message, "403")
	assert.Len(t, st.Errors, 3)
	assert.Zero(t, st.UploadedBytes, "nothing was stored")
	assert.Empty(t, v.remote())

	v.advance(time.Minute)
	v.mustRun()
	st = v.e.Status()
	assert.Empty(t, st.Errors)
	assert.Empty(t, st.Message)
	assert.EqualValues(t, len("alpha")+len("beta")+len(big), st.UploadedBytes)
}

// A run with one failed file says so with that file's error.
func TestOneFailedFileMessage(t *testing.T) {
	v := newEnv(t, storage.Copy{})
	v.write("a.txt", "alpha")
	v.fake.Fail(gcstest.OpPut, 1, http.StatusForbidden)
	require.Error(t, v.run())
	st := v.e.Status()
	assert.Equal(t, storage.StateError, st.State)
	assert.True(t, strings.HasPrefix(st.Message, "1 file failed: a.txt: "), st.Message)
}
