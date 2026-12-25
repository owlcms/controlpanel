package shared

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// isGitData tells whether a file or folder links a copy of a repository to its history: .git, which is a folder in a clone
// and a file in a submodule or worktree, and the definition of the submodules.
func isGitData(name string) bool {
	return name == ".git" || name == ".gitmodules"
}

// CreateZipArchive creates a zip file from a directory. Plugins are often copied from a repository: the git data is left out.
func CreateZipArchive(sourceDir, zipPath string, progressCallback func(float64)) error {
	// Count total files first for progress tracking
	var totalFiles int
	filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if path != sourceDir && isGitData(info.Name()) {
				return filepath.SkipDir
			}
		} else if !isGitData(info.Name()) {
			totalFiles++
		}
		return nil
	})

	zipFile, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("failed to create zip file: %w", err)
	}
	defer zipFile.Close()

	zipWriter := zip.NewWriter(zipFile)
	defer zipWriter.Close()

	var processedFiles int
	err = filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Get relative path
		relPath, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}

		// Skip the root directory itself
		if relPath == "." {
			return nil
		}
		if isGitData(info.Name()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Create zip header
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}

		// Use forward slashes in zip paths
		header.Name = filepath.ToSlash(relPath)

		if info.IsDir() {
			header.Name += "/"
		} else {
			header.Method = zip.Deflate
		}

		writer, err := zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}

		if !info.IsDir() {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()

			_, err = io.Copy(writer, file)
			if err != nil {
				return err
			}

			processedFiles++
			if progressCallback != nil && totalFiles > 0 {
				progressCallback(float64(processedFiles) / float64(totalFiles))
			}
		}

		return nil
	})

	return err
}
