package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"

	"controlpanel/shared"
)

// printRuntimeStage rewrites the same line while downloading, and starts a new one for the extraction.
func printRuntimeStage(out io.Writer) func(shared.RuntimeStage) {
	return func(stage shared.RuntimeStage) {
		if stage.Fraction < 0 {
			fmt.Fprintf(out, "\n%s", stage.Text)
			return
		}
		fmt.Fprintf(out, "\r%s", stage.Text)
	}
}

func checkRuntimesAtHeadlessStartup(in *bufio.Reader, interactive bool, out, errOut io.Writer) {
	missing := installedModuleRuntimes().Missing()
	if !missing.Any() {
		return
	}

	message := fmt.Sprintf("The installed modules require %s.", missing.Describe())
	fmt.Fprintln(errOut, message)
	log.Print(message)
	if !interactive {
		fmt.Fprintln(errOut, "Nothing was installed; use the GUI or start interactively.")
		return
	}

	fmt.Fprint(out, "Download and install now? [Y/n] ")
	answer, readErr := in.ReadString('\n')
	if readErr != nil && len(answer) == 0 {
		fmt.Fprintf(errOut, "Cannot read the choice: %v\n", readErr)
		return
	}
	answer = strings.TrimSpace(strings.ToLower(answer))
	if answer != "" && answer != "y" && answer != "yes" {
		return
	}
	if err := shared.EnsureRuntimes(missing, printRuntimeStage(out), nil); err != nil {
		fmt.Fprintf(errOut, "\nInstallation failed: %v\n", err)
		return
	}
	fmt.Fprintln(out)
}

func executeREPLJava(args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: java status | java update")
	}
	switch args[0] {
	case "status":
		installed, err := shared.InspectJava("jdk-25")
		if errors.Is(err, shared.ErrJavaNotInstalled) {
			fmt.Fprintf(out, "installed: none\nminimum:   %s\n", shared.MinimumJavaVersion)
			return nil
		}
		if err != nil {
			return err
		}
		meets, err := shared.JavaVersionAtLeast(installed.Version, shared.MinimumJavaVersion)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "installed: %s\nminimum:   %s\naccepted:   %t\npath:       %s\n",
			installed.Version, shared.MinimumJavaVersion, meets, installed.Home)
		return nil
	case "update":
		result, err := updateJavaHeadless(true, out)
		if err != nil {
			return err
		}
		if result.Updated {
			fmt.Fprintf(out, "Java updated from %s to %s\n",
				displayJavaVersion(result.Previous), result.Current)
		} else {
			fmt.Fprintf(out, "Java %s is already current\n", result.Current)
		}
		return nil
	default:
		return fmt.Errorf("usage: java status | java update")
	}
}

func updateJavaHeadless(latest bool, out io.Writer) (*shared.JavaUpdateResult, error) {
	cancel := make(chan bool)
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	done := make(chan struct{})
	var cancelOnce sync.Once
	go func() {
		select {
		case <-interrupt:
			cancelOnce.Do(func() { close(cancel) })
		case <-done:
		}
	}()
	defer func() {
		signal.Stop(interrupt)
		close(done)
	}()

	progress := func(downloaded, total int64) {
		if total > 0 {
			fmt.Fprintf(out, "\rDownloading Java... %.1f%%", float64(downloaded)/float64(total)*100)
		}
	}
	extracting := func() { fmt.Fprintf(out, "\n%s", shared.ExtractStage("Java").Text) }
	var result *shared.JavaUpdateResult
	var updateErr error
	_, err := shared.SerializeJavaUpdate(func() (*shared.JavaUpdateResult, error) {
		if latest {
			result, updateErr = shared.UpdateToLatestJava(progress, extracting, cancel)
		} else {
			result, updateErr = shared.EnsureMinimumJava(progress, extracting, cancel)
		}
		return result, updateErr
	})
	fmt.Fprintln(out)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func ensureJavaForHeadlessLaunch(out io.Writer) error {
	installed, err := shared.InspectJava("jdk-25")
	if err == nil {
		meets, compareErr := shared.JavaVersionAtLeast(installed.Version, shared.MinimumJavaVersion)
		if compareErr != nil {
			return compareErr
		}
		if !meets {
			fmt.Fprintf(out, "warning: installed Java %s is below required %s; use 'java update'\n",
				installed.Version, shared.MinimumJavaVersion)
		}
		return nil
	}
	if !errors.Is(err, shared.ErrJavaNotInstalled) {
		return err
	}
	result, err := updateJavaHeadless(false, out)
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("Java installation cancelled")
	}
	if err != nil {
		return fmt.Errorf("installing required Java: %w", err)
	}
	if result == nil || result.Current == "" {
		return fmt.Errorf("Java installation did not produce a runtime")
	}
	return nil
}
