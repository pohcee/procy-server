package cli

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/pohcee/procy-server/share/models"

	chclient "github.com/pohcee/procy-server/client"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
)

func readAttributesFile(cfgPath string) (models.Attributes, error) {

	attributes := models.Attributes{}

	data, err := os.ReadFile(cfgPath)

	if err != nil {
		return models.Attributes{}, err
	}

	err = json.Unmarshal(data, &attributes)

	return attributes, err
}

// runsAnything reports whether the server may run more than chosen commands: scripts, which no list limits, or commands
// with the default lists. With lists of its own, the device allows only what they say.
func runsAnything(c *clientconfig.Config) bool {
	rc := c.RemoteCommands
	return rc.Enabled && (c.RemoteScripts.Enabled ||
		slices.Equal(rc.Allow, defaultCommandsAllow) && slices.Equal(rc.Order[:], defaultCommandsOrder) &&
			(len(rc.Deny) == 0 || slices.Equal(rc.Deny, defaultCommandsDeny))) // the installer writes an empty deny list
}

func DecodeConfig(cfgPath string, pFlags *pflag.FlagSet, overrideConfigWithCLIArgs bool) (*chclient.ClientConfigHolder, error) {

	viperCfg := preconfigureViperReader(cfgPath)

	config := &chclient.ClientConfigHolder{Config: &clientconfig.Config{}}

	if overrideConfigWithCLIArgs {
		BindPFlagsToViperConfig(pFlags, viperCfg)
	}

	if err := chshare.DecodeViperConfig(viperCfg, config.Config, nil); err != nil {
		return nil, err
	}

	switch hasEnabled := viperCfg.InConfig("doors.enabled"); {
	case hasEnabled && !config.Doors.Enabled:
		config.Doors.FromServer = false // enabled = false turns all of them off
	case !viperCfg.InConfig("doors.from_server"):
		config.Doors.SetFromServer(runsAnything(config.Config), config.Connections.AcceptsServer())
	}
	if !viperCfg.InConfig("doors.enabled") {
		config.Doors.EnableByLines()
	}
	config.Doors.NormalizeKeys()

	if !viperCfg.InConfig("storage.enabled") {
		config.Storage.EnableByRemoteCommands(config.RemoteCommands.Enabled)
	}
	if f := viperCfg.ConfigFileUsed(); f != "" {
		if abs, err := filepath.Abs(f); err == nil {
			if _, err := os.Stat(abs); err == nil {
				config.ConfigFile = abs
			}
		}
	}

	if config.InterpreterAliases == nil {
		config.InterpreterAliases = map[string]string{}
	}

	if overrideConfigWithCLIArgs {
		if err := readArgsFromCLI(pFlags, config); err != nil {
			return nil, err
		}
	}

	readAdditionalAttributes(config)

	return config, nil
}

func preconfigureViperReader(cfgPath string) *viper.Viper {
	viperCfg := viper.New()
	viperCfg.SetConfigType("toml")

	SetViperConfigDefaults(viperCfg)

	if cfgPath != "" {
		viperCfg.SetConfigFile(cfgPath)
	} else {
		viperCfg.AddConfigPath(".")
		viperCfg.SetConfigName("rport.conf")
	}
	return viperCfg
}

func readArgsFromCLI(pFlags *pflag.FlagSet, config *chclient.ClientConfigHolder) error {
	args := pFlags.Args()

	if len(args) > 0 {
		config.Client.Server = args[0]
		config.Client.Remotes = args[1:]
	}

	scheme, err := pFlags.GetString("scheme")
	if err != nil {
		return err
	}
	config.Tunnels.Scheme = scheme

	proxy, err := pFlags.GetBool("enable-reverse-proxy")
	if err != nil {
		return err
	}
	config.Tunnels.ReverseProxy = proxy

	HostHeader, err := pFlags.GetString("host-header")
	if err != nil {
		return err
	}
	config.Tunnels.HostHeader = HostHeader

	return nil
}

func readAdditionalAttributes(config *chclient.ClientConfigHolder) {
	if len(config.Config.Client.AttributesFilePath) > 0 {
		file, err := readAttributesFile(config.Config.Client.AttributesFilePath)
		if err != nil {
			log.Println("error reading attributes_file", err) // logger is not initialized yet
			log.Println("ignoring attributes_file")
			// don't panic - file doesn't have to be read successfully
		} else {
			fmt.Printf("extending config by extra client attributes file %v\n", file)
			config.Client.Tags = file.Tags
			config.Client.Labels = file.Labels
		}
	}
}
