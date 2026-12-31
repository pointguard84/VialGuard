//go:build !windows

package main

func swapAndRestartWindowsExe(currentExe, stagedExe string) error {
	return nil
}
