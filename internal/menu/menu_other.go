//go:build !darwin

package menu

import (
	"context"
	"fmt"
)

// Run reports that the menu bar is a macOS process.
func Run(context.Context, string) error {
	return fmt.Errorf("ashore menu runs on macOS")
}

// Preview reports that panel rendering is a macOS process.
func Preview(string) error {
	return fmt.Errorf("ashore menu runs on macOS")
}
