package chserver

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/sharedstorage"
)

// An add-only location shares its folder with no other location of the organization in the same bucket.
func TestStorageLocationOverlapAPI(t *testing.T) {
	a := newStorageAPI(t)
	key := testServiceAccountKey(t, "copier@example-project.iam.gserviceaccount.com")
	loc := func(name, prefix string, addOnly bool) map[string]any {
		return map[string]any{"name": name, "bucket": "example-archive", "prefix": prefix, "access": "key", "key": key,
			"add_only": addOnly}
	}
	backups := a.location(loc("Backups", "a", true))

	// nested: inside, around, the same folder
	for _, in := range []map[string]any{loc("Inside", "a/b", false), loc("Around", "", false), loc("Same", "a/", false)} {
		got := a.code(http.StatusConflict, "root", http.MethodPost, "/storage/locations", in)
		assert.Contains(t, got, `"location_overlap"`)
		assert.Contains(t, got, `\"Backups\" (id `+backups.ID+`)`)
		assert.Contains(t, got, `"kind":"location","id":"`+backups.ID+`"`)
	}

	// moved over it, or turned add-only over another
	files := a.location(loc("Files", "b", false))
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+files.ID,
		loc("Files", "a/files", false)), "location_overlap")
	top := a.location(loc("Top", "c", false))
	a.location(loc("Inner", "c/d", false))
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+top.ID,
		loc("Top", "c", true)), "location_overlap")
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+backups.ID,
		loc("Backups", "", true)), "location_overlap")
	a.ok(http.StatusOK, "root", http.MethodPut, "/storage/locations/"+backups.ID, loc("Nightly", "a", true))
}

// Shared storage writes and deletes everywhere in its folder: never in an add-only location.
func TestStorageLocationAddOnlySharedAPI(t *testing.T) {
	a := newSharedAPI(t)
	key := testServiceAccountKey(t, "shared@example-project.iam.gserviceaccount.com")
	vault := a.location(map[string]any{"name": "Vault", "bucket": "example-vault", "access": "key", "key": key, "add_only": true})
	got := a.code(http.StatusBadRequest, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": vault.ID, "folder": "shared"})
	assert.Contains(t, got, sharedstorage.ErrCodeInvalid)
	assert.Contains(t, got, "add-only")

	l := a.ownLocation()
	a.ok(http.StatusOK, "root", http.MethodPut, "/shared-storage",
		map[string]any{"enabled": true, "place": "location", "location_id": l.ID, "folder": "shared"})
	assert.Contains(t, a.code(http.StatusConflict, "root", http.MethodPut, "/storage/locations/"+l.ID,
		map[string]any{"name": "Own", "bucket": "example-archive", "prefix": "procy", "access": "key", "add_only": true}),
		"location_in_use")
}
