package models

import (
	"math"
	"strconv"
	"strings"

	"github.com/mertbahardogan/escope/internal/constants"
)

const sizeUnits = "kmgtpe"

func ParseSize(sizeStr string) int64 {
	value := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(sizeStr)), constants.ByteSuffix)
	multiplier := int64(1)
	if len(value) > 0 {
		if unit := strings.IndexByte(sizeUnits, value[len(value)-1]); unit >= 0 {
			value = strings.TrimSpace(value[:len(value)-1])
			for range unit + 1 {
				multiplier *= constants.BytesInKB
			}
		}
	}
	if multiplier == 1 {
		if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
			return n
		}
	}
	n, err := strconv.ParseFloat(value, 64)
	bytes := n * float64(multiplier)
	if err != nil || math.IsNaN(bytes) || bytes < 0 || bytes >= math.MaxInt64 {
		return 0
	}
	return int64(bytes)
}

func FormatBytes(bytes int64) string {
	if bytes == 0 {
		return "0b"
	}

	const unit = constants.BytesInKB
	if bytes < unit {
		return strconv.FormatInt(bytes, 10) + "b"
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return strconv.FormatFloat(float64(bytes)/float64(div), 'f', 1, 64) + string(sizeUnits[exp]) + "b"
}
