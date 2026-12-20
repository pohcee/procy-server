package cli

import (
	"fmt"
	"io"

	"github.com/spf13/pflag"

	chclient "github.com/pohcee/procy-server/client"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/switches"
)

// PrintSwitches writes the switches of a client with this config and these flags to w, as the JSON that the running
// client writes to switches.json. It only reads the config.
func PrintSwitches(cfgPath string, pFlags *pflag.FlagSet, w io.Writer) error {
	viperCfg := preconfigureViperReader(cfgPath)
	BindPFlagsToViperConfig(pFlags, viperCfg)
	config := &clientconfig.Config{}
	if err := chshare.DecodeViperConfig(viperCfg, config, nil); err != nil {
		// This error can quote a value, such as a password. switches.Read says where the mistake is without that.
		if cfgPath != "" {
			if _, err := switches.Read(cfgPath); err != nil {
				return fmt.Errorf("invalid config: %w", err)
			}
		}
		return fmt.Errorf("invalid config %s: a setting has a wrong type or value", cfgPath)
	}
	if args := pFlags.Args(); len(args) > 0 {
		config.Client.Server = args[0]
	}
	b, err := chclient.Switches(config).JSON()
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
