//go:build !linux

package mediaexec

import "errors"

func queryCaps(string) (uint32, error) { return 0, errors.New("V4L2 is Linux's") }
