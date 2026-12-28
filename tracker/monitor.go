package tracker

import (
	"controlpanel/shared/i18n"
	"fmt"
	"log"
	"time"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

func monitorProcess(done <-chan error, port string) chan error {
	result := make(chan error, 1)
	go func() {
		// Try connecting to the port for up to 30 seconds (Node.js starts faster than Java)
		timeout := time.After(30 * time.Second)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case err := <-done:
				if err != nil {
					result <- fmt.Errorf("process failed: %w", err)
				} else {
					result <- fmt.Errorf("process exited before becoming ready")
				}
				return
			case <-timeout:
				result <- fmt.Errorf("timed out waiting for process to become ready")
				return
			case <-ticker.C:
				if shared.CheckPort(port) == nil {
					// Port is responding, process is ready
					result <- nil
					return
				}
			}
		}
	}()
	return result
}

func stopProcess(version string, stopBtn *widget.Button, downloadGroup, versionCont *fyne.Container, statusLbl *widget.Label, w fyne.Window) {
	log.Printf("Stopping owlcms-tracker %s...\n", version)
	statusLbl.SetText(i18n.T("Program.Stopping", "Tracker "+version))

	port := GetPort()
	if activeRuntime != nil && activeRuntime.Port != "" {
		port = activeRuntime.Port
	}

	killedByUs = true

	var err error
	if currentProcess != nil && currentProcess.Process != nil {
		pid := currentProcess.Process.Pid
		log.Printf("Stopping owned owlcms-tracker process with Go process handle (PID: %d)", pid)
		err = shared.StopOwnedProcess(currentProcess, 10*time.Second)
	} else {
		err = shared.EnsurePortFree(port)
	}
	if err != nil {
		killedByUs = false
		shared.ShowError(i18n.Error("Program.StopFailed", "Tracker "+version, err), w)
		return
	}

	log.Printf("owlcms-tracker %s has been stopped (port %s freed)\n", version, port)
	statusLbl.SetText(i18n.T("Program.Stopped", "Tracker "+version))
	currentProcess = nil
	clearRuntimeState()

	stopBtn.Hide()
	stopContainer.Hide()

	// Restore UI using centralized mode switching (prevents desync).
	_ = downloadGroup
	_ = versionCont
	setTrackerTabMode(w)

	urlLink.Hide()
	if appDirLink != nil {
		appDirLink.Hide()
	}
	if tailLogLink != nil {
		tailLogLink.Hide()
	}
	releaseTrackerLock()
}
