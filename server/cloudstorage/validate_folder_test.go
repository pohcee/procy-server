package cloudstorage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFolderName(t *testing.T) {
	for name, want := range map[string]string{"site-1": "site-1", "a/b\\c": "a-b-c", "c:x*?": "c-x--", "x. .": "x", "..": "", "Büro 2": "Büro 2"} {
		assert.Equal(t, want, FolderName(name), name)
	}
}
