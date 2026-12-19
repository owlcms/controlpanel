package shared

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ErrFFmpegNotFound reports that no usable FFmpeg could be located or installed.
var ErrFFmpegNotFound = errors.New("ffmpeg not found")

const ffmpegDownloadPage = "https://ffmpeg.org/download.html"

// Oldest FFmpeg release accepted for the copy that the control panel downloads.
// Keep this in step with ffmpegReleaseBranch.
const (
	ffmpegMinMajor = 9
	ffmpegMinMinor = 1
)

const (
	// Numbered release from BtbN (shared builds with libraries). The "master"
	// builds are not used: they change daily and can drop options we rely on.
	ffmpegReleaseBranch = "9.1"
	ffmpegDownloadBase  = "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-n" + ffmpegReleaseBranch + "-latest-"

	ffmpegWindowsURL    = ffmpegDownloadBase + "win64-gpl-shared-" + ffmpegReleaseBranch + ".zip"
	ffmpegLinuxAmd64URL = ffmpegDownloadBase + "linux64-gpl-shared-" + ffmpegReleaseBranch + ".tar.xz"
	ffmpegLinuxArm64URL = ffmpegDownloadBase + "linuxarm64-gpl-shared-" + ffmpegReleaseBranch + ".tar.xz"

	// BtbN has no macOS builds. These are the signed static builds of the same
	// release, with one archive per program. The site's "latest release" links are
	// not used: they would move to the next major release, and often return 404.
	// When changing the release, also change the checksums in getFFmpegDownloads.
	ffmpegMacBase     = "https://ffmpeg.martin-riedl.de/download/macos/"
	ffmpegMacArm64URL = ffmpegMacBase + "arm64/1795207104_" + ffmpegReleaseBranch + "/"
	ffmpegMacAmd64URL = ffmpegMacBase + "amd64/1795212433_" + ffmpegReleaseBranch + "/"
)

// ffmpegDownload is one archive to download and extract.
type ffmpegDownload struct {
	url    string
	sha256 string // expected checksum, empty when the archive has no fixed content
	subdir string // where to extract, relative to the FFmpeg directory
}

// GetSharedFFmpegDir returns the shared FFmpeg installation directory
// under the control panel root, at the same level as java/ and node/.
func GetSharedFFmpegDir() string {
	return filepath.Join(GetRuntimeDir(), "ffmpeg")
}

// FindLocalFFmpeg searches for an FFmpeg executable in the shared control panel
// directory.  Returns the full path or empty string if not found.
func FindLocalFFmpeg() string {
	return findFFmpegIn(GetSharedFFmpegDir())
}

func findFFmpegIn(ffmpegDir string) string {
	if _, err := os.Stat(ffmpegDir); err != nil {
		return ""
	}

	var exeName string
	if GetGoos() == "windows" {
		exeName = "ffmpeg.exe"
	} else {
		exeName = "ffmpeg"
	}

	// Archives extract into a named subdirectory (e.g. ffmpeg-7.1-full_build/).
	// Scan for <subdir>/bin/<exeName>.
	entries, err := os.ReadDir(ffmpegDir)
	if err != nil {
		return ""
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(ffmpegDir, entry.Name(), "bin", exeName)
		if _, err := os.Stat(candidate); err == nil {
			// For Linux shared builds verify lib/ exists next to bin/
			if GetGoos() == "linux" {
				libDir := filepath.Join(ffmpegDir, entry.Name(), "lib")
				if st, err := os.Stat(libDir); err != nil || !st.IsDir() {
					continue
				}
			}
			log.Printf("Found shared FFmpeg at: %s", candidate)
			return candidate
		}
	}

	// Also check bin/ directly under ffmpegDir (flat layout)
	directCandidate := filepath.Join(ffmpegDir, "bin", exeName)
	if _, err := os.Stat(directCandidate); err == nil {
		return directCandidate
	}

	return ""
}

// systemFFmpegSearchDirs lists well-known package manager install locations.
// GUI apps launched from Finder/Dock (macOS) or a desktop launcher (Linux) do
// not inherit the login shell PATH, so these must be probed explicitly.
func systemFFmpegSearchDirs() []string {
	switch GetGoos() {
	case "darwin":
		return []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin"}
	case "linux":
		return []string{"/usr/local/bin", "/usr/bin", "/snap/bin"}
	default:
		return nil
	}
}

func findFFmpegInSearchDirs() string {
	for _, dir := range systemFFmpegSearchDirs() {
		candidate := filepath.Join(dir, "ffmpeg")
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return ""
}

// FindSystemFFmpeg locates an ffmpeg executable outside the control panel.
// On macOS the package manager directories are checked before the PATH, because
// the PATH of a Finder-launched app is the bare launchd one and never contains
// Homebrew.  Elsewhere the PATH wins so a user-chosen build takes precedence.
func FindSystemFFmpeg() string {
	if GetGoos() == "darwin" {
		if path := findFFmpegInSearchDirs(); path != "" {
			return path
		}
	}
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path
	}
	return findFFmpegInSearchDirs()
}

// FindFFmpeg returns the bundled FFmpeg if installed, otherwise a system one.
func FindFFmpeg() string {
	if local := FindLocalFFmpeg(); local != "" {
		return local
	}
	return FindSystemFFmpeg()
}

// ffmpegMissingMarkdown explains how to install FFmpeg on platforms where the
// control panel cannot download a bundled build.
func ffmpegMissingMarkdown() string {
	return "### FFmpeg not found\n\n" +
		"The video modules need FFmpeg. Install it either way:\n\n" +
		"- Use an installer from the [FFmpeg download page](" + ffmpegDownloadPage + ")\n" +
		"- Install the `ffmpeg` package with your package manager\n\n" +
		"Then restart the control panel.\n"
}

// ShowFFmpegError reports err to the user, using a rich dialog with clickable
// links when FFmpeg is simply missing.
func ShowFFmpegError(err error, w fyne.Window) {
	if !errors.Is(err, ErrFFmpegNotFound) {
		dialog.ShowError(err, w)
		return
	}

	body := widget.NewRichTextFromMarkdown(ffmpegMissingMarkdown())
	body.Wrapping = fyne.TextWrapWord

	d := dialog.NewCustom("FFmpeg Not Found", "Close", body, w)
	d.Resize(fyne.NewSize(520, 300))
	d.Show()
}

// getFFmpegDownloads returns the archives to download for a platform.
func getFFmpegDownloads(goos, goarch string) ([]ffmpegDownload, error) {
	switch goos + "/" + goarch {
	case "windows/amd64", "windows/arm64":
		return []ffmpegDownload{{url: ffmpegWindowsURL}}, nil
	case "linux/amd64":
		return []ffmpegDownload{{url: ffmpegLinuxAmd64URL}}, nil
	case "linux/arm64":
		return []ffmpegDownload{{url: ffmpegLinuxArm64URL}}, nil
	case "darwin/arm64":
		return macFFmpegDownloads(ffmpegMacArm64URL, goarch, map[string]string{
			"ffmpeg":  "1f66e9a690a7f1c9e60b012379f8869c11818d1797f45b21dbb2f2564ba61ae1",
			"ffprobe": "6ef2df5f575042923a28537ab37adf936f28bf3e7b85de23a1447ed447ec1dbd",
			"ffplay":  "aca254ff38e39185f833127edd003e2c1e3c766c588cc3780186a8eda75ebdf6",
		}), nil
	case "darwin/amd64":
		return macFFmpegDownloads(ffmpegMacAmd64URL, goarch, map[string]string{
			"ffmpeg":  "35b3d82cccc2c1d644d49d15f5e57eb913a08ef68f798042c90eecec62c51f1e",
			"ffprobe": "41ca7b7cba7992e33f1da3f1bf54db8ec103a4d387b1bfac3162062e8b1074ad",
			"ffplay":  "e4ee17a88e82f6c684a0d2ba27aea8d56b1198d4cbc95dada5688c702b650a9e",
		}), nil
	default:
		return nil, fmt.Errorf("unsupported platform for bundled FFmpeg: %s/%s", goos, goarch)
	}
}

// macFFmpegDownloads lists the macOS archives. Each holds a single program at its
// root, so they are extracted to the <name>/bin layout of the other platforms.
func macFFmpegDownloads(baseURL, goarch string, checksums map[string]string) []ffmpegDownload {
	subdir := filepath.Join("ffmpeg-"+ffmpegReleaseBranch+"-macos-"+goarch, "bin")
	var downloads []ffmpegDownload
	for _, name := range []string{"ffmpeg", "ffprobe", "ffplay"} {
		downloads = append(downloads, ffmpegDownload{url: baseURL + name + ".zip", sha256: checksums[name], subdir: subdir})
	}
	return downloads
}

// verifySHA256 checks the content of a file against its expected checksum.
func verifySHA256(path, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	if actual := hex.EncodeToString(hash.Sum(nil)); actual != expected {
		return fmt.Errorf("wrong checksum for %s: got %s, expected %s", filepath.Base(path), actual, expected)
	}
	return nil
}

// fetchFFmpegArchive downloads one archive and extracts it under destDir.
func fetchFFmpegArchive(download ffmpegDownload, destDir string, progress ProgressCallback, cancel <-chan bool) error {
	archivePath := filepath.Join(destDir, path.Base(download.url))
	log.Printf("Downloading FFmpeg from: %s", download.url)
	if err := DownloadArchive(download.url, archivePath, progress, cancel); err != nil {
		return fmt.Errorf("downloading FFmpeg: %w", err)
	}
	if download.sha256 != "" {
		if err := verifySHA256(archivePath, download.sha256); err != nil {
			return fmt.Errorf("checking FFmpeg download: %w", err)
		}
	}

	extractDir := filepath.Join(destDir, download.subdir)
	log.Printf("Extracting FFmpeg to: %s", extractDir)
	var err error
	if strings.HasSuffix(archivePath, ".zip") {
		err = ExtractZip(archivePath, extractDir)
	} else {
		err = ExtractTarXz(archivePath, extractDir)
	}
	if err != nil {
		return fmt.Errorf("extracting FFmpeg: %w", err)
	}
	if err := os.Remove(archivePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("warning: could not remove %s: %v", archivePath, err)
	}
	return nil
}

var ffmpegReleasePattern = regexp.MustCompile(`^ffmpeg version n?(\d+)\.(\d+)`)

// checkFFmpegVersionOutput verifies that the output of "ffmpeg -version" names a
// release that is recent enough. Development builds ("N-130314-g...") carry no
// release number, so they cannot be compared and are refused.
func checkFFmpegVersionOutput(output string) error {
	firstLine, _, _ := strings.Cut(output, "\n")
	firstLine = strings.TrimSpace(firstLine)
	match := ffmpegReleasePattern.FindStringSubmatch(firstLine)
	if match == nil {
		return fmt.Errorf("not a numbered FFmpeg release: %q", firstLine)
	}
	major, majorErr := strconv.Atoi(match[1])
	minor, minorErr := strconv.Atoi(match[2])
	if err := errors.Join(majorErr, minorErr); err != nil {
		return fmt.Errorf("reading FFmpeg version %q: %w", firstLine, err)
	}
	if major < ffmpegMinMajor || (major == ffmpegMinMajor && minor < ffmpegMinMinor) {
		return fmt.Errorf("FFmpeg %d.%d is older than the required %d.%d", major, minor, ffmpegMinMajor, ffmpegMinMinor)
	}
	return nil
}

// checkDownloadedFFmpeg runs a downloaded ffmpeg and verifies its version.
func checkDownloadedFFmpeg(ffmpegPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffmpegPath, "-version")
	ConfigureNoConsoleWindow(cmd)
	if GetGoos() == "linux" {
		libDir := filepath.Join(filepath.Dir(filepath.Dir(ffmpegPath)), "lib")
		if existing := os.Getenv("LD_LIBRARY_PATH"); existing != "" {
			libDir += ":" + existing
		}
		cmd.Env = UpsertEnv(os.Environ(), "LD_LIBRARY_PATH", libDir)
	}
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("running %s -version: %w", ffmpegPath, err)
	}
	return checkFFmpegVersionOutput(string(output))
}

// replaceDirectory puts newDir in the place of targetDir. If that fails, for
// example because a program in targetDir is running, targetDir is left as it was.
func replaceDirectory(newDir, targetDir string) error {
	backupDir := targetDir + ".old"
	if err := os.RemoveAll(backupDir); err != nil {
		return fmt.Errorf("removing %s: %w", backupDir, err)
	}
	hadTarget := true
	if err := os.Rename(targetDir, backupDir); errors.Is(err, os.ErrNotExist) {
		hadTarget = false
	} else if err != nil {
		return fmt.Errorf("moving %s aside: %w", targetDir, err)
	}
	if err := os.Rename(newDir, targetDir); err != nil {
		if hadTarget {
			if restoreErr := os.Rename(backupDir, targetDir); restoreErr != nil {
				return fmt.Errorf("installing %s: %w (and restoring the previous copy failed: %v)", targetDir, err, restoreErr)
			}
		}
		return fmt.Errorf("installing %s: %w", targetDir, err)
	}
	if err := os.RemoveAll(backupDir); err != nil {
		log.Printf("warning: could not remove %s: %v", backupDir, err)
	}
	return nil
}

// DownloadAndInstallFFmpeg downloads FFmpeg, checks its version, and installs it
// in the shared directory. A copy that is already there is replaced only once the
// new one is known to work. Returns the path to the installed ffmpeg executable.
func DownloadAndInstallFFmpeg(progressCallback func(downloaded, total int64), cancel <-chan bool) (string, error) {
	goos := GetGoos()
	downloads, err := getFFmpegDownloads(goos, GetGoarch())
	if err != nil {
		return "", err
	}

	ffmpegDir := GetSharedFFmpegDir()
	if err := EnsureDir0755(filepath.Dir(ffmpegDir)); err != nil {
		return "", fmt.Errorf("creating runtime directory: %w", err)
	}
	// Same parent as the final directory, so that it can be renamed into place.
	stagingDir, err := os.MkdirTemp(filepath.Dir(ffmpegDir), "ffmpeg-download-")
	if err != nil {
		return "", fmt.Errorf("creating ffmpeg download directory: %w", err)
	}
	defer os.RemoveAll(stagingDir)
	if err := os.Chmod(stagingDir, 0755); err != nil {
		return "", fmt.Errorf("setting permissions on %s: %w", stagingDir, err)
	}

	for i, download := range downloads {
		// Each archive fills an equal share of the progress bar.
		progress := func(downloaded, total int64) {
			if progressCallback != nil && total > 0 {
				progressCallback(int64(i)*total+downloaded, int64(len(downloads))*total)
			}
		}
		if err := fetchFFmpegArchive(download, stagingDir, progress, cancel); err != nil {
			return "", err
		}
	}

	staged := findFFmpegIn(stagingDir)
	if staged == "" {
		return "", fmt.Errorf("FFmpeg executable not found in the archive from %s", downloads[0].url)
	}

	// Make executables +x on non-Windows
	if goos != "windows" {
		binDir := filepath.Dir(staged)
		for _, name := range []string{"ffmpeg", "ffprobe", "ffplay"} {
			p := filepath.Join(binDir, name)
			if _, statErr := os.Stat(p); statErr == nil {
				os.Chmod(p, 0755)
			}
		}
	}

	if err := checkDownloadedFFmpeg(staged); err != nil {
		return "", fmt.Errorf("checking downloaded FFmpeg: %w", err)
	}
	if err := replaceDirectory(stagingDir, ffmpegDir); err != nil {
		return "", err
	}

	result := FindLocalFFmpeg()
	if result == "" {
		return "", fmt.Errorf("FFmpeg executable not found after installation in %s", ffmpegDir)
	}
	log.Printf("FFmpeg installed successfully at: %s", result)
	return result, nil
}

// EnsureFFmpegPrerequisite checks for FFmpeg in the shared directory,
// downloads it if it is missing or older than the required release, and falls
// back to the system PATH only when the download is not possible (e.g.
// unsupported platform). If an outdated copy cannot be replaced, for example
// because there is no network, that copy stays in use.
//
// This blocks on a network download and drives a progress dialog, so it must
// be called from a background goroutine, never from the Fyne main goroutine.
func EnsureFFmpegPrerequisite(w fyne.Window) (string, error) {
	log.Println("FFmpeg check: looking for bundled FFmpeg in shared directory")
	ffmpegDir := GetSharedFFmpegDir()
	log.Printf("FFmpeg check: shared directory is %s", ffmpegDir)

	downloads, urlErr := getFFmpegDownloads(GetGoos(), GetGoarch())

	// Already installed in the shared directory?
	existing := FindLocalFFmpeg()
	if existing != "" {
		if urlErr != nil {
			// We do not provide FFmpeg on this platform, so we set no minimum either.
			log.Printf("FFmpeg check: already installed at %s — using it", existing)
			return existing, nil
		}
		versionErr := checkDownloadedFFmpeg(existing)
		if versionErr == nil {
			log.Printf("FFmpeg check: already installed at %s — using it", existing)
			return existing, nil
		}
		log.Printf("FFmpeg check: %s needs replacing: %v", existing, versionErr)
	} else {
		log.Println("FFmpeg check: not found in shared directory")
	}

	// Try to download our own copy first.
	if urlErr != nil {
		// Platform not supported for bundled FFmpeg — fall back to system PATH.
		log.Printf("FFmpeg check: %v", urlErr)
		if systemFFmpeg := FindSystemFFmpeg(); systemFFmpeg != "" {
			log.Printf("FFmpeg check: falling back to system FFmpeg at %s", systemFFmpeg)
			return systemFFmpeg, nil
		}
		log.Println("FFmpeg check: no system FFmpeg found either — giving up")
		return "", ErrFFmpegNotFound
	}

	log.Printf("FFmpeg check: will download bundled FFmpeg from %s", downloads[0].url)

	cancel := make(chan bool)
	var progressBar *widget.ProgressBar
	var progressDialog dialog.Dialog
	fyne.DoAndWait(func() {
		progressBar = widget.NewProgressBar()
		progressDialog = dialog.NewCustom("Installing FFmpeg", "Cancel", progressBar, w)
		progressDialog.SetOnClosed(func() {
			select {
			case cancel <- true:
			default:
			}
		})
		progressDialog.Show()
		progressBar.SetValue(0.01)
	})

	path, err := DownloadAndInstallFFmpeg(func(downloaded, total int64) {
		if total > 0 {
			progress := float64(downloaded) / float64(total)
			fyne.Do(func() {
				progressBar.SetValue(progress)
			})
		}
	}, cancel)

	fyne.DoAndWait(func() {
		progressBar.SetValue(1.0)
		progressDialog.Hide()
	})

	if err != nil {
		if existing != "" && FindLocalFFmpeg() == existing {
			log.Printf("FFmpeg check: could not replace FFmpeg (%v) — keeping %s", err, existing)
			return existing, nil
		}
		// Download failed — try system PATH as last resort.
		log.Printf("FFmpeg check: download/install failed (%v) — trying system FFmpeg as last resort", err)
		if systemFFmpeg := FindSystemFFmpeg(); systemFFmpeg != "" {
			log.Printf("FFmpeg check: falling back to system FFmpeg at %s", systemFFmpeg)
			return systemFFmpeg, nil
		}
		log.Println("FFmpeg check: no system FFmpeg found either — giving up")
		return "", fmt.Errorf("FFmpeg installation failed: %w", err)
	}

	log.Printf("FFmpeg check: successfully installed bundled FFmpeg at %s", path)
	return path, nil
}
