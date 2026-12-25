//go:build windows

package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"usb-stylist/internal/winapi"
)

func findAppBrowser() string {
	local := os.Getenv("LOCALAPPDATA")
	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		filepath.Join(local, `Microsoft\Edge\Application\msedge.exe`),
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		filepath.Join(local, `Google\Chrome\Application\chrome.exe`),
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// LaunchUI opens the app in a dedicated frameless Edge/Chrome app window (falling back to default browser).
// Returns (usedAppWindow, cleanupFn). When usedAppWindow is true, onExit is invoked once the window closes.
func LaunchUI(url string, onExit func()) (bool, func()) {
	browser := findAppBrowser()
	if browser != "" {
		tmpDir, err := os.MkdirTemp("", "usb-stylist-ui-*")
		if err == nil {
			args := []string{
				"--app=" + url,
				"--user-data-dir=" + tmpDir,
				"--window-size=1240,820",
				"--no-first-run",
				"--no-default-browser-check",
				"--disable-extensions",
				"--disable-features=msEdgeSidebarV2",
			}
			cmd := exec.Command(browser, args...)
			if err := cmd.Start(); err == nil {
				cleanup := func() {
					_ = os.RemoveAll(tmpDir)
				}
				go func() {
					_ = cmd.Wait()
					// Edge sometimes spawns a short-lived bootstrap process; give a moment before cleanup
					time.Sleep(300 * time.Millisecond)
					cleanup()
					if onExit != nil {
						onExit()
					}
				}()
				return true, cleanup
			}
			_ = os.RemoveAll(tmpDir)
		}
	}

	// Fallback: open in default system browser
	_ = winapi.OpenWithDefaultBrowser(url)
	return false, func() {}
}
