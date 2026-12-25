package installutils

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ProcessLocalZipFile handles a ZIP file selected from the file system
func ProcessLocalZipFile(zipPath string, w fyne.Window, owlcmsInstallDir string,
	copyFile func(string, string) error,
	updateExplanation func(),
	recomputeVersionList func(fyne.Window),
	checkForNewerVersion func()) {
	shared.ProcessLocalZipFile(zipPath, w, "4.24.1", func(zipPath, version string) {
		InstallLocalZipFile(zipPath, version, w, owlcmsInstallDir, copyFile, updateExplanation, recomputeVersionList, checkForNewerVersion)
	})
}

// IsAllDigits checks if a string contains only digits
func IsAllDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0
}

// GetInstallationDirectoryName determines the directory name for installing a version,
// handling collisions by adding version suffixes to metadata.
// For versions with metadata (e.g., 1.0.0-rc02+fhq):
//   - First collision: 1.0.0-rc02+fhq.01
//   - Second collision: 1.0.0-rc02+fhq.02
//
// For versions without metadata (e.g., 1.0.0):
//   - First collision: 1.0.0+01
//   - Second collision: 1.0.0+02
//
// Returns the final directory name (just the name, not the full path)
func GetInstallationDirectoryName(baseVersion string, owlcmsInstallDir string) string {
	basePath := filepath.Join(owlcmsInstallDir, baseVersion)

	// Check if the base version directory already exists
	if _, err := os.Stat(basePath); os.IsNotExist(err) {
		// No collision, use base version as-is
		return baseVersion
	}

	// Collision detected - need to add version suffix
	// Determine if version has metadata
	var versionPrefix, metadata string
	if strings.Contains(baseVersion, "+") {
		// Has metadata: split on + and build pattern with .NN suffix on metadata
		parts := strings.Split(baseVersion, "+")
		versionPrefix = parts[0] + "+"
		metadata = parts[1]
	} else {
		// No metadata: we'll add +NN
		versionPrefix = baseVersion + "+"
		metadata = ""
	}

	// Scan for existing versioned directories
	maxSuffix := 0
	entries, err := os.ReadDir(owlcmsInstallDir)
	if err != nil {
		// If we can't read the directory, just use .01
		// (the installation will fail with a more appropriate error if there's a real issue)
		maxSuffix = 0
	} else {
		// Build pattern to match existing versioned directories
		var pattern *regexp.Regexp
		if metadata != "" {
			// Pattern: versionPrefix + metadata + .NN (e.g., "1.0.0-rc02+fhq.01")
			escapedMetadata := regexp.QuoteMeta(metadata)
			pattern = regexp.MustCompile(fmt.Sprintf(`^%s%s\.(\d{2})$`,
				regexp.QuoteMeta(versionPrefix), escapedMetadata))
		} else {
			// Pattern: versionPrefix + NN (e.g., "1.0.0+01")
			pattern = regexp.MustCompile(fmt.Sprintf(`^%s(\d{2})$`,
				regexp.QuoteMeta(versionPrefix)))
		}

		for _, entry := range entries {
			if entry.IsDir() {
				matches := pattern.FindStringSubmatch(entry.Name())
				if len(matches) == 2 {
					// Extract the number suffix
					var suffix int
					if _, err := fmt.Sscanf(matches[1], "%d", &suffix); err == nil {
						if suffix > maxSuffix {
							maxSuffix = suffix
						}
					}
				}
			}
		}
	}

	// Build the next version number
	nextSuffix := maxSuffix + 1
	if metadata != "" {
		return fmt.Sprintf("%s%s.%02d", versionPrefix, metadata, nextSuffix)
	}
	return fmt.Sprintf("%s%02d", versionPrefix, nextSuffix)
}

// InstallLocalZipFile installs from a local ZIP file
func InstallLocalZipFile(zipPath, version string, w fyne.Window, owlcmsInstallDir string,
	copyFile func(string, string) error,
	updateExplanation func(),
	recomputeVersionList func(fyne.Window),
	checkForNewerVersion func()) {
	// Create a custom progress dialog
	progressBar := widget.NewProgressBar()
	progressBar.SetValue(0.1)
	messageLabel := widget.NewLabel(fmt.Sprintf("Installing OWLCMS %s from local file...", version))
	content := container.NewVBox(messageLabel, progressBar)
	progressDialog := dialog.NewCustom(
		"Installing OWLCMS",
		"Please wait...",
		content,
		w)
	progressDialog.Show()

	// Ensure the owlcms directory exists
	owlcmsDir := owlcmsInstallDir
	if _, err := os.Stat(owlcmsDir); os.IsNotExist(err) {
		if err := shared.EnsureDir0755(owlcmsDir); err != nil {
			progressDialog.Hide()
			dialog.ShowError(fmt.Errorf("creating owlcms directory: %w", err), w)
			return
		}
	}

	originalFileName := filepath.Base(zipPath)
	destOriginalPath := filepath.Join(owlcmsDir, originalFileName)

	messageLabel.SetText("Copying ZIP file...")
	messageLabel.Refresh()

	progressBar.SetValue(0.3)

	// Preserve a copy of the ZIP file in the installation directory for reference
	if zipPath != destOriginalPath {
		err := copyFile(zipPath, destOriginalPath)
		if err != nil {
			progressDialog.Hide()
			dialog.ShowError(fmt.Errorf("failed to copy ZIP file: %w", err), w)
			return
		}
	}

	go func() {
		// Determine final installation directory name, handling collisions
		finalVersionName := GetInstallationDirectoryName(version, owlcmsInstallDir)
		finalExtractPath := filepath.Join(owlcmsDir, finalVersionName)

		fyne.Do(func() {
			progressBar.SetValue(0.5)
			messageLabel.SetText("Extracting files...")
			messageLabel.Refresh()
		})

		// Use the original copied file for extraction
		log.Printf("Extracting ZIP file to: %s\n", finalExtractPath)
		err := shared.ExtractZip(destOriginalPath, finalExtractPath)
		if err != nil {
			fyne.Do(func() {
				progressDialog.Hide()
				dialog.ShowError(fmt.Errorf("extraction failed: %w", err), w)
			})
			return
		}

		// Log when extraction is done
		log.Println("Extraction completed")

		runtimeErr := shared.EnsureRuntimes(shared.Runtimes{Java: true, Node: true}, func(text string) {
			fyne.Do(func() { messageLabel.SetText(text) })
		}, nil)

		// Show success panel with installation details
		message := fmt.Sprintf(
			"Successfully installed OWLCMS version %s\n\n"+
				"Location: %s\n\n"+
				"The program files have been extracted to the above directory.\n\n",
			finalVersionName, finalExtractPath)

		fyne.Do(func() {
			progressBar.SetValue(1.0)
			updateExplanation()
			progressDialog.Hide()
			dialog.ShowInformation("Installation Complete", message, w)
			if runtimeErr != nil {
				dialog.ShowError(runtimeErr, w)
			}
			recomputeVersionList(w)
			checkForNewerVersion()
		})
	}()
}

// ZipCurrentSetup creates a ZIP file of a selected installed version
func ZipCurrentSetup(w fyne.Window, owlcmsInstallDir string,
	getAllInstalledVersions func() []string,
	selectSaveZip func(fyne.Window, string, func(string, error))) {
	versions := getAllInstalledVersions()
	if len(versions) == 0 {
		dialog.ShowError(fmt.Errorf("no versions installed to zip"), w)
		return
	}

	// Create a dialog to select which version to zip
	versionSelect := widget.NewSelect(versions, func(selected string) {})
	versionSelectContainer := container.NewGridWrap(fyne.NewSize(360, versionSelect.MinSize().Height), versionSelect)
	if len(versions) == 1 {
		versionSelect.Selected = versions[0]
	}

	dialog.ShowForm("Zip Current Setup",
		"Create ZIP",
		"Cancel",
		[]*widget.FormItem{
			widget.NewFormItem("Select version to zip", versionSelectContainer),
		},
		func(ok bool) {
			if !ok || versionSelect.Selected == "" {
				return
			}

			version := versionSelect.Selected
			sourceDir := filepath.Join(owlcmsInstallDir, version)

			// Check if directory exists
			if _, err := os.Stat(sourceDir); os.IsNotExist(err) {
				dialog.ShowError(fmt.Errorf("version directory does not exist: %s", version), w)
				return
			}

			// Validate version name (allows Unicode in metadata)
			if err := shared.ValidateVersionName(version); err != nil {
				dialog.ShowError(fmt.Errorf("invalid version name: %w", err), w)
				return
			}

			baseVersion, existingMetadata := shared.ParseVersionWithBuild(version)
			existingMetadata = shared.NormalizeVersionMetadata(existingMetadata)

			// Preserve existing metadata and append the export timestamp.
			timestamp := time.Now().Format("2006-01-02T150405")
			metadata := timestamp
			if existingMetadata != "" {
				metadata = existingMetadata + "." + timestamp
			}
			zipFileName := fmt.Sprintf("owlcms_%s+%s.zip", baseVersion, metadata)

			// Ask user where to save the zip file using platform-specific dialog
			selectSaveZip(w, zipFileName, func(zipPath string, err error) {
				if err != nil {
					dialog.ShowError(fmt.Errorf("failed to select save location: %w", err), w)
					return
				}
				if zipPath == "" {
					// User cancelled
					return
				}

				// Create progress dialog
				progressBar := widget.NewProgressBar()
				messageLabel := widget.NewLabel(fmt.Sprintf("Creating ZIP file for version %s...", version))
				progressContent := container.NewVBox(messageLabel, progressBar)
				progressDialog := dialog.NewCustom(
					"Creating ZIP",
					"Please wait...",
					progressContent,
					w)
				progressDialog.Show()

				go func() {
					defer fyne.Do(progressDialog.Hide)

					// Create the zip file
					err := shared.CreateZipArchive(sourceDir, zipPath, func(progress float64) {
						fyne.Do(func() {
							progressBar.SetValue(progress)
						})
					})

					if err != nil {
						fyne.Do(func() {
							dialog.ShowError(fmt.Errorf("failed to create ZIP file: %w", err), w)
						})
						return
					}

					fyne.Do(func() {
						dialog.ShowInformation("Success",
							fmt.Sprintf("Successfully created ZIP file:\n%s", zipPath), w)
					})
				}()
			})
		}, w)
}
