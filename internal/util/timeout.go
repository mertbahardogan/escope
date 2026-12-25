package util

import (
	"context"
	"time"

	"github.com/mertbahardogan/escope/internal/config"
	"github.com/mertbahardogan/escope/internal/constants"
)

func CreateTimeoutContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), time.Duration(getDefaultTimeout())*time.Second)
}

func ExecuteWithTimeout[T any](fn func(context.Context) (T, error)) (T, error) {
	ctx, cancel := CreateTimeoutContext()
	defer cancel()
	return fn(ctx)
}

func getDefaultTimeout() int {
	timeout, err := config.GetConnectionTimeout()
	if err != nil {
		return constants.DefaultTimeout
	}
	return timeout
}
