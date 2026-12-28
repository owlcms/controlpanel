package shared

import (
	"controlpanel/shared/i18n"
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
// Node.js, Firmata needs Java, the video modules need FFmpeg.
type Runtimes struct {
	Java   bool
	Node   bool
	FFmpeg bool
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
	if needed.FFmpeg {
		missing.FFmpeg = ffmpegNeedsInstall()
	}
	return missing
}

// Any tells whether at least one runtime is in the set.
func (runtimes Runtimes) Any() bool {
	return runtimes.Java || runtimes.Node || runtimes.FFmpeg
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
	if runtimes.FFmpeg {
		names = append(names, "FFmpeg "+ffmpegReleaseBranch)
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return i18n.T("Common.And", strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
}

// RuntimeStage tells what the installation of a runtime is doing. Fraction is the part done, from 0 to 1, or negative
// when it cannot be measured.
type RuntimeStage struct {
	Text     string
	Fraction float64
}

// DownloadStage is the first stage of an installation.
func DownloadStage(name string, downloaded, total int64) RuntimeStage {
	fraction := 0.0
	if total > 0 {
		fraction = float64(downloaded) / float64(total)
	}
	return RuntimeStage{Text: i18n.T("Install.Downloading", name) + fmt.Sprintf(" %.0f%%", 100*fraction), Fraction: fraction}
}

// ExtractStage is the second stage of an installation, which can take much longer than the download.
func ExtractStage(name string) RuntimeStage {
	return RuntimeStage{Text: i18n.T("Install.Extracting", name), Fraction: -1}
}

// EnsureNode returns a Node.js program that is recent enough, downloading the latest LTS release when there is none.
// extracting is called, if not nil, once the download is done and the extraction starts.
func EnsureNode(progress ProgressCallback, extracting func()) (string, error) {
	if node, err := FindLocalNodeForVersion(MinimumNodeVersion, GetGoos); err == nil {
		return node, nil
	}
	version, err := FindLatestNodeRelease("")
	if err != nil {
		return "", fmt.Errorf("find Node.js release: %w", err)
	}
	node, err := DownloadAndInstallNode(version, progress, extracting)
	if err != nil {
		return "", fmt.Errorf("install Node.js: %w", err)
	}
	return node, nil
}

// EnsureRuntimes installs the runtimes that are needed and missing. It does not use the user interface: status receives
// what is being done, and cancel stops the Java download. It must not run on the UI thread.
func EnsureRuntimes(needed Runtimes, status func(RuntimeStage), cancel <-chan bool) error {
	missing := needed.Missing()
	stages := func(name string) (ProgressCallback, func()) {
		status(DownloadStage(name, 0, 0))
		return func(downloaded, total int64) { status(DownloadStage(name, downloaded, total)) },
			func() { status(ExtractStage(name)) }
	}
	if missing.Java {
		progress, extracting := stages("Java")
		if _, err := SerializeJavaUpdate(func() (*JavaUpdateResult, error) {
			return EnsureMinimumJava(progress, extracting, cancel)
		}); err != nil {
			return fmt.Errorf("install Java: %w", err)
		}
	}
	if missing.Node {
		if _, err := EnsureNode(stages("Node.js")); err != nil {
			return err
		}
	}
	if missing.FFmpeg {
		progress, extracting := stages("FFmpeg")
		if _, err := DownloadAndInstallFFmpeg(progress, extracting, cancel); err != nil {
			return fmt.Errorf("install FFmpeg: %w", err)
		}
	}
	return nil
}
