package monitoring

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/client/monitoring/fs"
	"github.com/pohcee/procy-server/client/monitoring/networking"
	"github.com/pohcee/procy-server/client/netcards"
	"github.com/pohcee/procy-server/client/system"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

// Monitor measures this computer while it is connected and sends the measurements to the server. It runs what the
// client's file sets, with the settings of the server over it (Apply).
type Monitor struct {
	logger     *logger.Logger
	systemInfo system.SysInfo
	file       clientconfig.MonitoringConfig
	cards      func() ([]devicesettings.NetworkCard, error)

	mtx         sync.RWMutex
	conn        ssh.Conn
	measurement *models.Measurement
	config      clientconfig.MonitoringConfig // what runs: file with the server's settings
	connCtx     context.Context               //nolint:containedctx // set while started: a run made by Apply ends with it
	stopRun     func()
	nets        *networking.NetHandler // of the last run

	applyMtx sync.Mutex // one Apply at a time
}

// run is one run of the measurements with a configuration that doesn't change.
type run struct {
	*Monitor
	config            clientconfig.MonitoringConfig
	fileSystemWatcher *fs.FileSystemWatcher
	netHandler        *networking.NetHandler
}

func NewMonitor(logger *logger.Logger, config clientconfig.MonitoringConfig, systemInfo system.SysInfo) *Monitor {
	return &Monitor{logger: logger, file: config, config: config, systemInfo: systemInfo, cards: netcards.List}
}

// newRun returns a run with config (mtx held).
func (m *Monitor) newRun(config clientconfig.MonitoringConfig) *run {
	fsWatcher := fs.NewWatcher(fs.FileSystemWatcherConfig{
		TypeInclude:                 config.FSTypeInclude,
		PathExclude:                 config.FSPathExclude,
		PathExcludeRecurse:          config.FSPathExcludeRecurse,
		Metrics:                     fs.DefaultMetrics(),
		IdentifyMountpointsByDevice: config.FSIdentifyMountpointsByDevice,
	}, m.logger)
	if m.nets == nil || !m.nets.Measures(&config) {
		m.nets = networking.NewNetHandler(&config)
	}
	return &run{Monitor: m, config: config, fileSystemWatcher: fsWatcher, netHandler: m.nets}
}

// Start measures until Stop or the end of ctx.
func (m *Monitor) Start(ctx context.Context) {
	m.mtx.Lock()
	defer m.mtx.Unlock()
	m.connCtx = ctx
	m.startRun()
}

// startRun ends the run and starts one with m.config, while started (mtx held).
func (m *Monitor) startRun() {
	if m.stopRun != nil {
		m.stopRun()
		m.stopRun = nil
	}
	if m.connCtx == nil || !m.config.Enabled {
		return
	}
	ctx, cancel := context.WithCancel(m.connCtx)
	m.stopRun = cancel
	go m.newRun(m.config).refreshLoop(ctx)
	m.logger.Debugf("Monitoring started")
}

func (m *Monitor) Stop() {
	m.mtx.Lock()
	defer m.mtx.Unlock()
	m.conn = nil
	m.connCtx = nil
	if m.stopRun == nil {
		return
	}
	m.stopRun()
	m.stopRun = nil
	m.logger.Debugf("Monitoring stopped")
}

func (r *run) refreshLoop(ctx context.Context) {
	for {
		measurement := r.createMeasurement(ctx)
		if ctx.Err() != nil {
			return
		}
		r.mtx.Lock()
		r.measurement = measurement
		r.mtx.Unlock()
		go r.sendMeasurement()

		// use of time.After is ok here as ctx.Done will be very rare
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.config.Interval):
		}
	}
}

func (r *run) createMeasurement(ctx context.Context) *models.Measurement {
	var newMeasurement = &models.Measurement{}

	newMeasurement.Timestamp = time.Now().UTC()

	cpuPercent, err := r.systemInfo.CPUPercent(ctx)
	if err == nil {
		newMeasurement.CPUUsagePercent = cpuPercent
	} else {
		r.logger.Debugf("Cannot measure cpu_usage_percent:" + err.Error())
	}
	memStats, err := r.systemInfo.MemoryStats(ctx)
	if err == nil {
		newMeasurement.MemoryUsagePercent = memStats.UsedPercent
	} else {
		r.logger.Debugf("Cannot measure memory_usage_percent:" + err.Error())
	}
	cpuPercentIOWait, err := r.systemInfo.CPUPercentIOWait(ctx)
	if err == nil {
		newMeasurement.IoUsagePercent = cpuPercentIOWait
	} else {
		r.logger.Debugf("Cannot measure io_usage_percent:" + err.Error())
	}

	fsMap, err := r.fileSystemWatcher.Results()
	if err == nil {
		newMeasurement.Mountpoints = fsMap.ToJSON()
	} else {
		r.logger.Debugf("Cannot measure mountpoints:" + err.Error())
	}

	netLan, netWan, err := r.netHandler.GetNets()
	if err == nil {
		newMeasurement.NetLan = netLan
		newMeasurement.NetWan = netWan
	} else {
		r.logger.Debugf("Cannot measure network bandwidth:" + err.Error())
	}
	return newMeasurement
}

// sends system measurement data to server using ssh-connection
func (m *Monitor) sendMeasurement() {
	t0 := time.Now()
	m.mtx.RLock()
	defer m.mtx.RUnlock()

	if m.conn == nil {
		m.logger.Debugf("Cannot send measurement. SSH connection missing. m.conn = nil")
	}

	if m.conn != nil && m.measurement != nil {
		data, err := json.Marshal(m.measurement)
		if err != nil {
			m.logger.Errorf("Could not marshal json for save_measurement: %v", err)
			return
		}

		_, _, err = m.conn.SendRequest(comm.RequestTypeSaveMeasurement, false, data)
		if err != nil {
			m.logger.Errorf("Could not send save_measurement: %v", err)
			return
		}
		m.logger.Debugf("%d bytes of monitoring measurements sent within %s", len(data), time.Since(t0))
	}

}

func (m *Monitor) SetConn(c ssh.Conn) {
	m.logger.Debugf("SSH Connection for monitoring set.")
	m.mtx.Lock()
	defer m.mtx.Unlock()

	m.conn = c
}
