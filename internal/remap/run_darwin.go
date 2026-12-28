package remap

import (
	"context"

	"ncm/internal/noir"
)

const Supported = false

var errUnsupported = noir.Refuse("NCM can change typed keys on Linux only")

func Run(context.Context, Rules, <-chan string) error {
	return errUnsupported
}

func Allowed() bool {
	return false
}

func Allow(context.Context) error {
	return errUnsupported
}
