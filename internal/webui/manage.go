package webui

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/record"
	"github.com/mertbahardogan/escope/internal/services"
)

const (
	applyHosts = "apply-hosts"
	hosts      = "hosts"
	saveHost   = "save-host"
	activeHost = "active-host"
	deleteHost = "delete-host"
	clearHosts = "clear-hosts"
	timeout    = "timeout"
	recording  = "recording"
	start      = "start"
	stop       = "stop"
	logTail    = "log"
)

var (
	errConfigFailure = errors.New(constants.WebConfigFailure)
	errRecordFailure = errors.New(constants.WebRecordFailure)
)

type hostInfo struct {
	Alias, DisplayName, Host, Username string
	Secure                             bool
}

type connections struct {
	Hosts     []hostInfo
	Active    string
	Timeout   int
	CanReload bool
}

func (s *toolServer) manage(action string, c Cluster, q toolRequest) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch action {
	case logTail:
		return record.LogTail(q.Log)
	case recording, start, stop:
		return s.recorder(action, c, q)
	}
	return s.connections(action, q)
}

func (s *toolServer) recorder(action string, c Cluster, q toolRequest) (any, error) {
	switch action {
	case start:
		if c.Client == nil || s.access.StartRecording == nil {
			return nil, errRecordFailure
		}
		if record.ValidateRecordIntervalSeconds(q.Seconds) != nil {
			return nil, errInvalid
		}
		if err := s.access.StartRecording(c.Alias, c.Host, q.Seconds); err != nil {
			return nil, errRecordFailure
		}
	case stop:
		if !q.Confirm {
			return nil, errInvalid
		}
		if err := record.StopRecording(); err != nil {
			return nil, errRecordFailure
		}
	}
	return record.RecordingStatus()
}

func (s *toolServer) connections(action string, q toolRequest) (any, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, errConfigFailure
	}
	service := services.NewConfigService()
	switch action {
	case applyHosts:
		if s.access.Reload == nil || !q.Confirm {
			return nil, errInvalid
		}
		s.replace(s.access.Reload(cfg))
		return true, nil
	case saveHost:
		if !config.ValidHost(q.Host) || strings.TrimSpace(q.Alias) == "" || strings.ContainsAny(q.Alias+q.DisplayName, "\r\n") {
			return nil, errInvalid
		}
		if _, ok := cfg.Hosts[q.Alias]; ok && !q.Confirm {
			return nil, errInvalid
		}
		conn := config.ConnectionConfig{Host: q.Host, DisplayName: strings.TrimSpace(q.DisplayName), Secure: q.Secure}
		if conn.Secure {
			conn.Username = q.Username
			conn.Password = q.Password
		}
		err = service.SaveHost(q.Alias, conn)
	case activeHost:
		err = service.SetActiveHost(q.Alias)
	case deleteHost:
		if !q.Confirm {
			return nil, errInvalid
		}
		err = service.DeleteHost(q.Alias)
	case clearHosts:
		if !q.Confirm {
			return nil, errInvalid
		}
		cfg.Hosts = make(map[string]config.ConnectionConfig)
		cfg.ActiveHost = ""
		err = config.Save(cfg)
	case timeout:
		if q.Seconds < 1 || q.Seconds > constants.WebMaxTimeout {
			return nil, errInvalid
		}
		err = service.SetConnectionTimeout(q.Seconds)
		if err == nil {
			s.timeout.Store(int64(time.Duration(q.Seconds) * time.Second))
		}
	}
	if err != nil {
		return nil, errConfigFailure
	}
	cfg, err = config.Load()
	if err != nil {
		return nil, errConfigFailure
	}
	out := connections{CanReload: s.access.Reload != nil, Hosts: []hostInfo{}, Active: cfg.ActiveHost, Timeout: cfg.Config.ConnectionTimeout}
	for alias, h := range cfg.Hosts {
		if !config.ValidHost(h.Host) {
			h.Host = ""
		}
		out.Hosts = append(out.Hosts, hostInfo{Alias: alias, DisplayName: h.DisplayName, Host: h.Host, Username: h.Username, Secure: h.Secure})
	}
	slices.SortFunc(out.Hosts, func(a, b hostInfo) int { return strings.Compare(a.Alias, b.Alias) })
	return out, nil
}
