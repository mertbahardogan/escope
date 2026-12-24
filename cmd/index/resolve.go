package index

import (
	"fmt"
	"strings"

	"github.com/mertbahardogan/escope/internal/indexsession"
)

func resolveIndexName(flagValue string) string {
	if s := strings.TrimSpace(flagValue); s != "" {
		return s
	}
	if idx, ok := indexsession.ReadSelectedIndex(); ok {
		return idx
	}
	return ""
}

func indexNameRequired() error {
	return fmt.Errorf("no index specified. Use --name <index-or-alias> or escope index use <index-or-alias>")
}
