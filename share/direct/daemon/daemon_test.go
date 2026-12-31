package daemon

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/pohcee/procy-server/share/direct"
)

const key = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"

func TestTokensAreCheckedUnlessTheConfigurationSaysOtherwise(t *testing.T) {
	keys := map[string]string{"k": key}
	for name, c := range map[string]struct {
		cfg   Config
		start bool
	}{
		"keys and device":    {Config{Device: "d", Keys: keys}, true},
		"neither":            {Config{}, false},
		"no keys":            {Config{Device: "d"}, false},
		"no device":          {Config{Keys: keys}, false},
		"unchecked":          {Config{UncheckedTokens: true}, true},
		"unchecked and keys": {Config{Device: "d", Keys: keys, UncheckedTokens: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			c.cfg.Listen, c.cfg.Target, c.cfg.Dir = "127.0.0.1:0", "127.0.0.1:9", t.TempDir()
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			started := false
			err := Run(ctx, c.cfg, slog.New(slog.DiscardHandler), func(direct.Program) { started = true; stop() })
			if started != c.start || (err == nil) != c.start {
				t.Fatalf("started: %v, error: %v", started, err)
			}
			if left, _ := os.ReadDir(c.cfg.Dir); !c.start && len(left) > 0 {
				t.Error("it left files behind")
			}
		})
	}
}
