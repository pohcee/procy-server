package cli

import (
	"fmt"
	"io"

	"github.com/spf13/pflag"

	chclient "github.com/pohcee/procy-server/client"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
)

// PrintDeviceKey writes the fingerprint of the device key in the configured data_dir, and nothing else, to w. It
// makes the key if there is none, as the client does at its start; a damaged key is an error and stays as it is.
func PrintDeviceKey(cfgPath string, pFlags *pflag.FlagSet, w io.Writer) error {
	viperCfg := preconfigureViperReader(cfgPath)
	BindPFlagsToViperConfig(pFlags, viperCfg)
	config := &clientconfig.Config{}
	if err := chshare.DecodeViperConfig(viperCfg, config, nil); err != nil {
		return fmt.Errorf("invalid config: %v", err)
	}
	k, err := chclient.LoadDeviceKey(config.Client.DataDir)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, k.Fingerprint())
	return err
}
