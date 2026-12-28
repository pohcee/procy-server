package gcstest_test

import (
	"context"
	"testing"

	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func TestLabels(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	got, err := c.Labels(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("no labels: %v %v", got, err)
	}
	f.SetLabels(map[string]string{"procy-organization": "org1"})
	got, err = c.Labels(context.Background())
	if err != nil || got["procy-organization"] != "org1" {
		t.Fatalf("labels: %v %v", got, err)
	}
}
