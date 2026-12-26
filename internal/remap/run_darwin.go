package remap

import (
	"context"

	"ncm/internal/noir"
)

const Supported = false

func Run(context.Context, Rules, <-chan string) error {
	return noir.Refuse("NCM can change typed keys on Linux only")
}
