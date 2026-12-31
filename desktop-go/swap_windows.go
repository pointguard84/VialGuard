//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// swapAndRestartWindowsExe launches a hidden helper batch script that waits for the current
// process to exit, retries replacing the .exe safely, relaunches VialGuard, and deletes itself.
func swapAndRestartWindowsExe(currentExe, stagedExe string) error {
	pid := os.Getpid()
	batPath := filepath.Join(os.TempDir(), fmt.Sprintf("vialguard_update_%d.bat", pid))
	batContent := fmt.Sprintf(
		"@echo off\r\n"+
			"setlocal\r\n"+
			"set \"STAGED=%s\"\r\n"+
			"set \"TARGET=%s\"\r\n"+
			"set /a TRIES=0\r\n"+
			":wait\r\n"+
			"ping -n 2 127.0.0.1 >NUL\r\n"+
			"set /a TRIES+=1\r\n"+
			"move /Y \"%%STAGED%%\" \"%%TARGET%%\" >NUL 2>&1\r\n"+
			"if exist \"%%STAGED%%\" (\r\n"+
			"  if %%TRIES%% LSS 20 goto wait\r\n"+
			")\r\n"+
			"start \"\" \"%%TARGET%%\"\r\n"+
			"del \"%%~f0\" >NUL 2>&1\r\n",
		stagedExe, currentExe,
	)
	if err := os.WriteFile(batPath, []byte(batContent), 0644); err != nil {
		return err
	}
	cmd := exec.Command("cmd.exe", "/C", batPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}
