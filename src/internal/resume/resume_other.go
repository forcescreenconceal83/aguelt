// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
//go:build !linux

package resume

import "errors"

func Supported() bool       { return false }
func Load() (string, error) { return "", nil }
func Save(string) error     { return errors.ErrUnsupported }
func Forget() error         { return nil }
