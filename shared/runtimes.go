package shared

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// MinimumNodeVersion is the oldest Node.js that runs Tracker: the one it is built and tested with.
const MinimumNodeVersion = "22.0.0"

// Runtimes tells which runtimes a module needs: OWLCMS needs Java and Node.js (for its built-in tracker), Tracker needs
// Node.js, Firmata needs Java.
type Runtimes struct {
	Java bool
	Node bool
}

// HasInstalledVersion tells whether a module has a version installed in its directory.
func HasInstalledVersion(installDir string) bool {
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		base, _ := ParseVersionWithBuild(entry.Name())
		if _, err := semver.NewVersion(base); err == nil {
			return true
		}
	}
	return false
}

// Missing returns the runtimes among the needed ones that are absent or too old.
func (needed Runtimes) Missing() Runtimes {
	var missing Runtimes
	if needed.Java {
		installed, err := InspectJava("jdk-25")
		switch {
		case errors.Is(err, ErrJavaNotInstalled):
			missing.Java = true
		case installed != nil:
			meets, compareErr := JavaVersionAtLeast(installed.Version, MinimumJavaVersion)
			if compareErr != nil {
				log.Printf("Cannot compare installed Java %s with minimum %s: %v", installed.Version, MinimumJavaVersion, compareErr)
			} else {
				missing.Java = !meets
			}
		case err != nil:
			log.Printf("Cannot inspect installed Java: %v", err)
		}
	}
	if needed.Node {
		_, err := FindLocalNodeForVersion(MinimumNodeVersion, GetGoos)
		missing.Node = err != nil
	}
	return missing
}

// Any tells whether at least one runtime is in the set.
func (runtimes Runtimes) Any() bool {
	return runtimes.Java || runtimes.Node
}

// Describe lists the runtimes of the set with their minimum versions.
func (runtimes Runtimes) Describe() string {
	var names []string
	if runtimes.Java {
		names = append(names, "Java "+MinimumJavaVersion)
	}
	if runtimes.Node {
		names = append(names, "Node.js "+MinimumNodeVersion)
	}
	return strings.Join(names, " and ")
}

// EnsureNode returns a Node.js program that is recent enough, downloading the latest LTS release when there is none.
func EnsureNode(progress ProgressCallback) (string, error) {
	if node, err := FindLocalNodeForVersion(MinimumNodeVersion, GetGoos); err == nil {
		return node, nil
	}
	version, err := FindLatestNodeRelease("")
	if err != nil {
		return "", fmt.Errorf("find Node.js release: %w", err)
	}
	node, err := DownloadAndInstallNode(version, progress)
	if err != nil {
		return "", fmt.Errorf("install Node.js: %w", err)
	}
	return node, nil
}

// EnsureRuntimes installs the runtimes that are needed and missing. It does not use the user interface: status receives
// what is being done, and cancel stops the Java download. It must not run on the UI thread.
func EnsureRuntimes(needed Runtimes, status func(string), cancel <-chan bool) error {
	missing := needed.Missing()
	report := func(name string) ProgressCallback {
		status(fmt.Sprintf("Downloading %s...", name))
		return func(downloaded, total int64) {
			if total > 0 {
				status(fmt.Sprintf("Downloading %s... %.0f%%", name, 100*float64(downloaded)/float64(total)))
			}
		}
	}
	if missing.Java {
		progress := report("Java")
		if _, err := SerializeJavaUpdate(func() (*JavaUpdateResult, error) {
			return EnsureMinimumJava(progress, cancel)
		}); err != nil {
			return fmt.Errorf("install Java: %w", err)
		}
	}
	if missing.Node {
		if _, err := EnsureNode(report("Node.js")); err != nil {
			return err
		}
	}
	return nil
}
