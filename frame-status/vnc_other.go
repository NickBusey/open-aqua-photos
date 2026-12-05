//go:build !darwin || !cgo

package main

import "net/url"

func openScreenSharingWithPassword(_ url.URL, _ string) (bool, error) {
	return false, nil
}
