package cli

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/pflag"

	clientdoors "github.com/pohcee/procy-server/client/doors"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
)

// DoorsHealth checks the health of the tunnels between devices of the running client whose data_dir the config
// names (client/doors.CheckHealth): nil and "ok" on w when they can take connections, else the reason. It changes
// nothing and needs no rights beyond reading the config and the health file.
func DoorsHealth(cfgPath string, pFlags *pflag.FlagSet, w io.Writer) error {
	viperCfg := preconfigureViperReader(cfgPath)
	BindPFlagsToViperConfig(pFlags, viperCfg)
	config := &clientconfig.Config{}
	if err := chshare.DecodeViperConfig(viperCfg, config, nil); err != nil {
		return fmt.Errorf("invalid config: %v", err)
	}
	if err := clientdoors.CheckHealth(config.Client.DataDir, time.Now()); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w, "ok")
	return err
}
