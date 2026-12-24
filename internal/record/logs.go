package record

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/monitor"
)

type Status struct {
	Active          string
	PID             int
	Logs            []string
	DefaultInterval int
}

func validLog(name string) bool {
	return filepath.Base(name) == name && strings.HasPrefix(name, constants.RecordLogFilenamePrefix) && strings.HasSuffix(name, constants.RecordLogFileExtension)
}

func RecordingStatus() (Status, error) {
	status := Status{DefaultInterval: constants.RecordIntervalSeconds}
	if s, err := readSession(); err == nil && processAlive(s.PID) {
		status.Active = filepath.Base(s.LogPath)
		status.PID = s.PID
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return status, err
	}
	files, err := os.ReadDir(filepath.Join(home, constants.RecordDesktopDir))
	if errors.Is(err, os.ErrNotExist) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	modified := make(map[string]time.Time)
	for _, entry := range files {
		if !entry.Type().IsRegular() || !validLog(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		modified[entry.Name()] = info.ModTime()
		status.Logs = append(status.Logs, entry.Name())
	}
	slices.SortFunc(status.Logs, func(a, b string) int {
		return cmp.Or(modified[b].Compare(modified[a]), strings.Compare(b, a))
	})
	return status, nil
}

func openLog(name string) (*os.File, int64, error) {
	if !validLog(name) {
		return nil, 0, os.ErrInvalid
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, 0, err
	}
	root, err := os.OpenRoot(filepath.Join(home, constants.RecordDesktopDir))
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, 0, os.ErrInvalid
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		f.Close()
		return nil, 0, os.ErrInvalid
	}
	return f, current.Size(), nil
}

func LogTail(name string) (string, error) {
	f, size, err := openLog(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	offset := max(0, size-constants.RecordLogTailBytes)
	data, err := io.ReadAll(io.NewSectionReader(f, offset, constants.RecordLogTailBytes))
	return string(data), err
}

func VectorCacheHistory(name string) (monitor.CacheHistory, error) {
	f, size, err := openLog(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readCacheHistory(io.LimitReader(f, size))
}

func readCacheHistory(r io.Reader) (monitor.CacheHistory, error) {
	var history monitor.CacheHistory
	err := readSections(r, constants.RecordSectionVectorCache, func(line []byte) {
		var sample monitor.CacheSample
		if json.Unmarshal(line, &sample) == nil && sample.At > 0 {
			history.Add(sample)
		}
	})
	return history, err
}

func PressureHistory(name, metric, node, source string) (monitor.PressureHistory, error) {
	f, size, err := openLog(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readPressureHistory(io.LimitReader(f, size), metric, node, source)
}

func readPressureHistory(r io.Reader, metric, node, source string) (monitor.PressureHistory, error) {
	var history monitor.PressureHistory
	var prev monitor.PressureSample
	err := readSections(r, constants.RecordSectionPressure, func(line []byte) {
		var sample monitor.PressureSample
		if json.Unmarshal(line, &sample) != nil || sample.At <= 0 {
			prev = monitor.PressureSample{}
			return
		}
		history.Add(sample.Compare(prev, metric, node, source))
		prev = sample
	})
	return history, err
}

func readSections(r io.Reader, section string, read func([]byte)) error {
	input := bufio.NewReader(r)
	marker := "--- " + section + " ---"
	next := false
	for {
		line, err := input.ReadString('\n')
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if next {
			read([]byte(line))
		}
		next = strings.TrimRight(line, "\r\n") == marker
	}
}

func JVMHistory(name, node string) (monitor.JVMHistory, error) {
	f, size, err := openLog(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readJVMHistory(io.LimitReader(f, size), node)
}

func readJVMHistory(r io.Reader, node string) (monitor.JVMHistory, error) {
	var h monitor.JVMHistory
	var tracker monitor.JVMTracker
	input := bufio.NewReader(r)
	var threads strings.Builder
	var section string
	for {
		line, err := input.ReadString('\n')
		if err == io.EOF {
			return h, nil
		}
		if err != nil {
			return nil, err
		}
		text := strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(text, constants.RecordTickPrefix):
			threads.Reset()
			section = ""
		case strings.HasPrefix(text, "--- ") && strings.HasSuffix(text, " ---"):
			section = strings.TrimSuffix(strings.TrimPrefix(text, "--- "), " ---")
			if section == constants.RecordSectionHotThreads {
				threads.Reset()
			}
		case section == constants.RecordSectionHotThreads:
			threads.WriteString(line)
		case section == constants.JVMField:
			var sample monitor.JVMSample
			if json.Unmarshal([]byte(line), &sample) != nil || sample.At <= 0 {
				tracker.Observe(monitor.JVMSample{}, node)
			} else {
				report := tracker.Observe(sample, node)
				report.AttachThreads(threads.String())
				h.Add(report)
			}
			threads.Reset()
			section = ""
		}
	}
}
