//go:build !windows

package kerberos

import "os"

func currentUID() int { return os.Getuid() }
