package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/connection"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type Session struct {
	PID     int    `yaml:"pid"`
	LogPath string `yaml:"log_path"`
}

func ValidateRecordIntervalSeconds(n int) error {
	if n < constants.RecordIntervalMinSeconds {
		return fmt.Errorf("record: --interval must be at least %d second(s)", constants.RecordIntervalMinSeconds)
	}
	if n > constants.RecordIntervalMaxSeconds {
		return fmt.Errorf("record: --interval cannot exceed %d seconds", constants.RecordIntervalMaxSeconds)
	}
	return nil
}

func resolveDesktopDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, constants.RecordDesktopDir)
	if err := os.MkdirAll(dir, constants.PrivateDirMode); err == nil {
		return dir, nil
	}
	return "", fmt.Errorf("desktop directory not found: %s", dir)
}

func DefaultLogPath() (string, error) {
	dir, err := resolveDesktopDir()
	if err != nil {
		return "", err
	}
	name := constants.RecordLogFilenamePrefix + time.Now().Format(constants.RecordLogFilenameTimeLayout) + constants.RecordLogFileExtension
	return filepath.Join(dir, name), nil
}

func sessionFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, constants.RecordSessionFileName), nil
}

func readSession() (*Session, error) {
	path, err := sessionFilePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New(constants.ErrRecordNoActiveSession)
		}
		return nil, err
	}
	var s Session
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.PID <= 1 || s.LogPath == constants.EmptyString {
		return nil, errors.New(constants.ErrRecordInvalidSession)
	}
	return &s, nil
}

func writeSession(s *Session) error {
	path, err := sessionFilePath()
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, constants.PrivateFileMode)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if err = errors.Join(writeErr, f.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}

func clearSession() error {
	path, err := sessionFilePath()
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func clusterLogIdentity(cmd *cobra.Command) (alias string, host string) {
	host = connection.CurrentHost()
	r := cmd.Root()
	if v, _ := r.PersistentFlags().GetString("alias"); v != constants.EmptyString {
		return v, host
	}
	if v, _ := r.PersistentFlags().GetString("host"); v != constants.EmptyString {
		return constants.EmptyString, host
	}
	if ah, err := config.GetActiveHost(); err == nil && ah != constants.EmptyString {
		return ah, host
	}
	return constants.EmptyString, host
}

func daemonChildPersistentArgs(cmd *cobra.Command) []string {
	r := cmd.Root()
	var out []string
	if v, _ := r.PersistentFlags().GetString("host"); v != constants.EmptyString {
		out = append(out, "-H", v)
	}
	if v, _ := r.PersistentFlags().GetString("username"); v != constants.EmptyString {
		out = append(out, "-u", v)
	}
	if v, _ := r.PersistentFlags().GetString("password"); v != constants.EmptyString {
		out = append(out, "-p", v)
	}
	if v, _ := r.PersistentFlags().GetBool("secure"); v {
		out = append(out, "--secure")
	}
	if v, _ := r.PersistentFlags().GetString("alias"); v != constants.EmptyString {
		out = append(out, "-a", v)
	}
	return out
}

func ApplyDaemonConnection(cmd *cobra.Command) error {
	var args []string
	if err := json.NewDecoder(cmd.InOrStdin()).Decode(&args); err != nil {
		return err
	}
	if err := cmd.Root().PersistentFlags().Parse(args); err != nil {
		return err
	}
	return connection.ApplyPersistentConnection(cmd)
}

func StartRecording(cmd *cobra.Command) error {
	if err := connection.ApplyPersistentConnection(cmd); err != nil {
		return err
	}
	intervalSec, err := cmd.Flags().GetInt("interval")
	if err != nil {
		return err
	}
	alias, _ := clusterLogIdentity(cmd)
	if alias != constants.EmptyString {
		return startRecording(alias, intervalSec, []string{"-a", alias})
	}
	return startRecording(alias, intervalSec, daemonChildPersistentArgs(cmd))
}

func DashboardStarter(cmd *cobra.Command) func(string, string, int) error {
	flags := cmd.Root().PersistentFlags()
	host, _ := flags.GetString("host")
	saved, _ := flags.GetString("alias")
	args := daemonChildPersistentArgs(cmd)
	return func(alias, target string, seconds int) error {
		if host != "" && saved == "" {
			return startRecording(constants.EmptyString, seconds, args)
		}
		cfg, err := config.LoadHost(alias)
		if err != nil || cfg.Host != target {
			return errors.New(constants.WebBadHost)
		}
		return startRecording(alias, seconds, []string{"-a", alias})
	}
}

func startRecording(alias string, intervalSec int, args []string) error {
	if s, err := readSession(); err == nil {
		if processAlive(s.PID) {
			return fmt.Errorf("record is already running (pid %d); run `escope record stop` before starting again", s.PID)
		}
		_ = clearSession()
	}
	if err := ValidateRecordIntervalSeconds(intervalSec); err != nil {
		return err
	}
	logPath, err := DefaultLogPath()
	if err != nil {
		return err
	}
	absPath, err := filepath.Abs(logPath)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, constants.PrivateFileMode)
	if os.IsExist(err) {
		f, err = os.CreateTemp(filepath.Dir(logPath), constants.RecordLogFilenamePrefix+"*"+constants.RecordLogFileExtension)
		if err == nil {
			logPath = f.Name()
			absPath = logPath
		}
	}
	if err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			_ = os.Remove(logPath)
		}
	}()
	if err := writeLogHeader(f, alias, intervalSec); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer writer.Close()
	c := exec.Command(os.Args[0], "record", "daemon", "--log", logPath, "--interval", strconv.Itoa(intervalSec))
	c.Stdin = reader
	prepareDetachedChild(c)
	err = c.Start()
	_ = reader.Close()
	if err != nil {
		return err
	}
	pid := c.Process.Pid
	if err := writeSession(&Session{PID: pid, LogPath: logPath}); err != nil {
		_ = c.Process.Kill()
		_ = c.Wait()
		return err
	}
	if err = json.NewEncoder(writer).Encode(args); err != nil {
		_ = c.Process.Kill()
		_ = c.Wait()
		_ = clearSession()
		return err
	}
	started = true
	go func() { _ = c.Wait() }()
	fmt.Printf("Recording to %s (pid %d)\n", absPath, pid)
	return nil
}

func StopRecording() error {
	if _, err := readSession(); err != nil {
		return err
	}
	return clearSession()
}
