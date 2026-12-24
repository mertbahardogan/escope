package connection

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
	"github.com/mertbahardogan/escope/internal/elastic"
	"github.com/spf13/cobra"
)

type Config struct {
	DisplayName string
	Host        string
	Username    string
	Password    string
	Secure      bool
}

var (
	once   sync.Once
	client *elasticsearch.Client
	conf   Config
)

func SetConfig(c Config) {
	conf = c
	once = sync.Once{}
	client = nil
}

func CurrentHost() string {
	return conf.Host
}

func SessionHostURL() (string, bool) {
	if h := strings.TrimSpace(CurrentHost()); h != "" {
		return h, true
	}
	alias, err := config.GetActiveHost()
	if err != nil || strings.TrimSpace(alias) == "" {
		return "", false
	}
	cfg, err := config.LoadHost(alias)
	if err != nil {
		return "", false
	}
	h := strings.TrimSpace(cfg.Host)
	if h == "" {
		return "", false
	}
	return h, true
}

func ClearConfig() {
	conf = Config{}
	once = sync.Once{}
	client = nil
}

func LoadConfigFromFile(alias string) error {
	cfg, err := config.LoadHost(alias)
	if err != nil {
		return err
	}
	if cfg.Host == constants.EmptyString {
		return fmt.Errorf("host is required")
	}
	if !config.ValidHost(cfg.Host) {
		return errors.New(constants.WebBadHost)
	}
	SetConfig(Config(cfg))
	return nil
}

func GetSavedConfig(alias string) Config {
	cfg, err := config.LoadHost(alias)
	if err != nil {
		return Config{}
	}
	return Config(cfg)
}

func ListSavedConfigs() ([]string, error) {
	return config.ListHosts()
}

func GetActiveHost() (string, error) {
	return config.GetActiveHost()
}

func GetClient() *elasticsearch.Client {
	if conf.Host == "" {
		aliases, err := ListSavedConfigs()
		if err != nil || len(aliases) == 0 {
			return nil
		}
		_ = LoadConfigFromFile(aliases[0])
	}

	if conf.Host == "" {
		return nil
	}

	once.Do(func() {
		client = elastic.NewClient(conf.Host, conf.Username, conf.Password, conf.Secure)
	})
	return client
}

func NewRecordSamplerClient() *elasticsearch.Client {
	if conf.Host == "" {
		return nil
	}
	return elastic.NewRecordSamplerClient(conf.Host, conf.Username, conf.Password, conf.Secure)
}

func TestConnection(cfg Config, timeoutSeconds int) error {
	if cfg.Host == "" {
		return fmt.Errorf("host is required")
	}

	if !config.ValidHost(cfg.Host) {
		return errors.New(constants.WebBadHost)
	}
	tempClient := elastic.NewClient(cfg.Host, cfg.Username, cfg.Password, cfg.Secure)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	res, err := tempClient.Ping(tempClient.Ping.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("connection failed: %w", err)
	}
	defer res.Body.Close()

	if res.IsError() {
		return fmt.Errorf("connection failed with status: %s", res.Status())
	}

	return nil
}

func ApplyPersistentConnection(cmd *cobra.Command) error {
	r := cmd.Root()
	aliasFlag, err := r.PersistentFlags().GetString("alias")
	if err != nil {
		return err
	}
	hostFlag, err := r.PersistentFlags().GetString("host")
	if err != nil {
		return err
	}
	usernameFlag, err := r.PersistentFlags().GetString("username")
	if err != nil {
		return err
	}
	passwordFlag, err := r.PersistentFlags().GetString("password")
	if err != nil {
		return err
	}
	secureFlag, err := r.PersistentFlags().GetBool("secure")
	if err != nil {
		return err
	}

	if aliasFlag != constants.EmptyString {
		if err := LoadConfigFromFile(aliasFlag); err != nil {
			return fmt.Errorf("cannot load host alias %q: %w", aliasFlag, err)
		}
		return nil
	}

	if hostFlag != constants.EmptyString {
		if !config.ValidHost(hostFlag) {
			return errors.New(constants.WebBadHost)
		}
		SetConfig(Config{
			Host:     hostFlag,
			Username: usernameFlag,
			Password: passwordFlag,
			Secure:   secureFlag,
		})
		return nil
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("cannot load host configuration: %w", err)
	}
	if len(cfg.Hosts) == 0 {
		return fmt.Errorf("%s\n%s\n%s", constants.ErrNoConfigurationFound, constants.MsgPleaseSetConfiguration, constants.MsgConfigSetExample)
	}
	if cfg.ActiveHost == constants.EmptyString {
		return fmt.Errorf("no active host set. Use 'escope config switch <alias>' to select one")
	}
	saved, ok := cfg.Hosts[cfg.ActiveHost]
	if !ok || saved.Host == constants.EmptyString {
		return fmt.Errorf("active host %q not found. Use 'escope config switch <alias>' to select one", cfg.ActiveHost)
	}
	if !config.ValidHost(saved.Host) {
		return errors.New(constants.WebBadHost)
	}
	SetConfig(Config(saved))
	return nil
}
