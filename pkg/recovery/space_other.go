//go:build !linux && !darwin && !freebsd && !dragonfly && !windows

package recovery

import "fmt"

func diskFree(string) (uint64, error) {
	return 0, fmt.Errorf("free disk space cannot be checked on this platform")
}
