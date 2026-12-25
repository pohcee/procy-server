package storage

import (
	"net/url"
	"slices"
	"testing"
)

func TestHelperEnv(t *testing.T) {
	env := []string{"PATH=/bin", "https_proxy=http://old:1", "HTTP_PROXY=http://old:2"}
	if got := helperEnv(env, nil); !slices.Equal(got, env) {
		t.Fatal("no [client] proxy: the environment as it is", got)
	}
	p, _ := url.Parse("http://proxy.example:3128")
	got := helperEnv(env, p)
	want := []string{"PATH=/bin", "HTTPS_PROXY=http://proxy.example:3128", "HTTP_PROXY=http://proxy.example:3128"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}
