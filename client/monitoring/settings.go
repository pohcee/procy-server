package monitoring

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/pohcee/procy-server/client/netcards"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/models"
)

// Apply runs the monitoring with s, the server's settings, over what the client's file sets; nil sets nothing. A
// setting that can't be used is as the file has it, and the reply says why. The measurements start again only when
// something changed.
func (m *Monitor) Apply(s *devicesettings.Monitoring) devicesettings.Reply {
	m.applyMtx.Lock()
	defer m.applyMtx.Unlock()
	cards, err := m.cards()
	if err != nil {
		m.logger.Errorf("network cards: %v", err)
	}
	config, problems := merge(m.file, s, cards)
	for _, p := range problems {
		m.logger.Errorf("setting %s from the server can't be used, the configuration file's applies: %s", p.Setting, p.Message)
	}
	m.set(config)
	return devicesettings.Reply{OK: len(problems) == 0, Problems: problems, Monitoring: running(config), NetworkCards: cards}
}

// Forget runs what the client's file sets.
func (m *Monitor) Forget() {
	m.applyMtx.Lock()
	defer m.applyMtx.Unlock()
	m.set(m.file)
}

func (m *Monitor) set(config clientconfig.MonitoringConfig) {
	m.mtx.Lock()
	defer m.mtx.Unlock()
	if reflect.DeepEqual(m.config, config) {
		return
	}
	m.config = config
	runs, _ := json.Marshal(running(config))
	m.logger.Infof("Monitoring settings changed: %s", runs)
	m.startRun()
}

func merge(c clientconfig.MonitoringConfig, s *devicesettings.Monitoring, cards []devicesettings.NetworkCard) (clientconfig.MonitoringConfig, []devicesettings.Problem) {
	if s == nil {
		return c, nil
	}
	var problems []devicesettings.Problem
	// each setting by itself: one that isn't allowed doesn't lose the others
	use := func(setting string, only devicesettings.Monitoring, apply func() error) {
		err := only.Validate()
		if err == nil {
			err = apply()
		}
		if err != nil {
			message := err.Error()
			var se *devicesettings.Error
			if errors.As(err, &se) {
				message = se.Message // without the setting's name
			}
			problems = append(problems, devicesettings.Problem{Setting: setting, Message: message})
		}
	}
	if s.Enabled != nil {
		c.Enabled = *s.Enabled
	}
	if s.IntervalS != nil {
		use(devicesettings.MonitoringInterval, devicesettings.Monitoring{IntervalS: s.IntervalS}, func() error {
			c.Interval = time.Duration(*s.IntervalS) * time.Second
			return nil
		})
	}
	if s.FSTypeInclude != nil {
		use(devicesettings.MonitoringFSTypeInclude, devicesettings.Monitoring{FSTypeInclude: s.FSTypeInclude}, func() error {
			c.FSTypeInclude = *s.FSTypeInclude
			return nil
		})
	}
	if s.FSPathExclude != nil {
		use(devicesettings.MonitoringFSPathExclude, devicesettings.Monitoring{FSPathExclude: s.FSPathExclude}, func() error {
			c.FSPathExclude = *s.FSPathExclude
			return nil
		})
	}
	if s.Network != nil {
		use(devicesettings.MonitoringNetwork, devicesettings.Monitoring{Network: s.Network}, func() error {
			lan, wan, err := chooseCards(*s.Network, cards)
			if err != nil {
				return err
			}
			c.LanCard, c.WanCard = lan, wan
			return nil
		})
	}
	return c, problems
}

func chooseCards(n devicesettings.Network, cards []devicesettings.NetworkCard) (lan, wan *models.NetworkCard, err error) {
	switch n.Mode {
	case devicesettings.NetworkOff:
		return nil, nil, nil
	case devicesettings.NetworkAuto:
		for _, c := range cards {
			if !c.DefaultRoute {
				continue
			}
			card := &models.NetworkCard{Name: c.Name, MaxSpeed: speed(0, c)}
			if netcards.Public(c) {
				return nil, card, nil
			}
			return card, nil, nil
		}
		return nil, nil, fmt.Errorf("no network card has the default route")
	}
	find := func(want *devicesettings.Card) (*models.NetworkCard, error) {
		if want == nil {
			return nil, nil
		}
		for _, c := range cards {
			if c.Name == want.Name {
				return &models.NetworkCard{Name: c.Name, MaxSpeed: speed(want.MaxMbps, c)}, nil
			}
		}
		return nil, fmt.Errorf("the device has no network card %q", want.Name)
	}
	if lan, err = find(n.LAN); err != nil {
		return nil, nil, err
	}
	if wan, err = find(n.WAN); err != nil {
		return nil, nil, err
	}
	return lan, wan, nil
}

func speed(want int, c devicesettings.NetworkCard) int {
	switch {
	case want > 0:
		return want
	case c.SpeedMbps > 0:
		return c.SpeedMbps
	}
	return devicesettings.DefaultMbps
}

func running(c clientconfig.MonitoringConfig) devicesettings.RunningMonitoring {
	card := func(c *models.NetworkCard) *devicesettings.Card {
		if c == nil {
			return nil
		}
		return &devicesettings.Card{Name: c.Name, MaxMbps: c.MaxSpeed}
	}
	return devicesettings.RunningMonitoring{Enabled: c.Enabled, IntervalS: int(c.Interval / time.Second),
		FSTypeInclude: append([]string{}, c.FSTypeInclude...), FSPathExclude: append([]string{}, c.FSPathExclude...),
		LAN: card(c.LanCard), WAN: card(c.WanCard)}
}
