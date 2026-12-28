package shared

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// A tracker has two folders for its plugins. The plugins folder has what their authors wrote, one folder per plugin. The
// instances folder has what the user saved and uploaded, in <plugin>/<instance>; it always follows the user from one version
// to the next.

const (
	trackerPluginsReadme = "README.md"
	trackerPluginsPages  = "pages" // web pages of the user, not a plugin
)

// ErrTrackerPluginsCancelled is returned when the user does not say which version of the plugins to keep.
var ErrTrackerPluginsCancelled = errors.New("cancelled: the plugins to keep were not selected")

// ChooseTrackerPlugins receives the plugins that are in both the old and the new version but differ, and returns those
// for which the old version is kept. It is called from a worker.
type ChooseTrackerPlugins func(plugins []string) (keepOld []string, err error)

// SelectOldTrackerPlugins returns the plugins for which the old version is kept. choose is called only when there
// are plugins to choose (see TrackerPluginsToChoose); without choose, the new version of every plugin is kept.
func SelectOldTrackerPlugins(oldPlugins, newPlugins string, choose ChooseTrackerPlugins) ([]string, error) {
	differing, err := TrackerPluginsToChoose(oldPlugins, newPlugins)
	if err != nil {
		return nil, fmt.Errorf("comparing the plugins: %w", err)
	}
	if len(differing) == 0 {
		return nil, nil
	}
	if choose == nil {
		log.Printf("Keeping the new version of the plugins that differ: %v", differing)
		return nil, nil
	}
	keepOld, err := choose(differing)
	if err != nil {
		return nil, err
	}
	log.Printf("Plugins that differ: %v; old version kept for: %v", differing, keepOld)
	return keepOld, nil
}

// CopyTrackerInstances copies the settings and the files of the user from the old version into the new one. An instance that
// is in both is replaced as a whole: a logo.svg must not remain beside the logo.png that the user replaced it with.
func CopyTrackerInstances(oldInstances, newInstances string) error {
	plugins, err := trackerFolders(oldInstances)
	if err != nil {
		return err
	}
	for _, plugin := range plugins {
		instances, err := trackerFolders(filepath.Join(oldInstances, plugin))
		if err != nil {
			return err
		}
		for _, instance := range instances {
			name := filepath.Join(plugin, instance)
			if err := replaceTrackerFolder(filepath.Join(oldInstances, name), filepath.Join(newInstances, name)); err != nil {
				return fmt.Errorf("copying the settings %s: %w", filepath.ToSlash(name), err)
			}
		}
	}
	return nil
}

// trackerFolders returns the names of the folders in a folder; none when it is missing. Those that the tracker had not finished
// writing or deleting have a name that starts with a dot.
func trackerFolders(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if info, err := os.Stat(filepath.Join(folder, entry.Name())); err == nil && info.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// CopyTrackerPlugins copies the plugins of the old version into the new one, each as a whole. A plugin that is in both is
// copied only if it is in keepOld.
func CopyTrackerPlugins(oldPlugins, newPlugins string, keepOld []string) error {
	entries, err := os.ReadDir(oldPlugins)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, name := range keepOld {
		keep[name] = true
	}
	if err := EnsureDir0755(newPlugins); err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		source, dest := filepath.Join(oldPlugins, name), filepath.Join(newPlugins, name)
		info, err := os.Stat(source)
		if err != nil {
			log.Printf("Skipping %s: %v", source, err) // link to a folder that is gone
			continue
		}
		if !info.IsDir() {
			if _, err := os.Stat(dest); err == nil && name == trackerPluginsReadme {
				continue // comes with the version
			}
			if err := copyPluginFile(source, dest); err != nil {
				return err
			}
			continue
		}
		if name == trackerPluginsPages {
			err = copyTrackerFolder(source, dest) // those of the new version that the user does not have remain
		} else if delivered, listErr := pluginFolderFiles(dest); listErr != nil {
			err = listErr
		} else if len(delivered) == 0 || keep[name] {
			err = replaceTrackerFolder(source, dest)
		}
		if err != nil {
			return fmt.Errorf("copying plugin %s: %w", name, err)
		}
	}
	return nil
}

// replaceTrackerFolder puts a copy of source in the place of dest. When dest is a link, its target is left as it is.
func replaceTrackerFolder(source, dest string) error {
	if err := os.RemoveAll(dest); err != nil {
		return WrapFileInUseError(dest, err)
	}
	return copyTrackerFolder(source, dest)
}

// copyTrackerFolder copies all the files of source into dest. source can be a link to a repository: its content is copied.
func copyTrackerFolder(source, dest string) error {
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	files, err := filesUnder(source, func(string) bool { return true })
	if err != nil {
		return err
	}
	for _, rel := range files {
		if err := copyPluginFile(filepath.Join(source, rel), filepath.Join(dest, rel)); err != nil {
			return err
		}
	}
	return nil
}

// TrackerPluginsToChoose returns the plugins that are in both folders and are not the same.
func TrackerPluginsToChoose(oldPlugins, newPlugins string) ([]string, error) {
	names, err := trackerFolders(oldPlugins) // sorted by name
	if err != nil {
		return nil, err
	}
	var differing []string
	for _, name := range names {
		if name == trackerPluginsPages {
			continue
		}
		oldFolder, newFolder := filepath.Join(oldPlugins, name), filepath.Join(newPlugins, name)
		oldFiles, err := pluginFolderFiles(oldFolder)
		if err != nil {
			return nil, err
		}
		newFiles, err := pluginFolderFiles(newFolder)
		if err != nil {
			return nil, err
		}
		if len(oldFiles) == 0 || len(newFiles) == 0 {
			continue
		}
		identical, err := samePluginFiles(oldFolder, oldFiles, newFolder, newFiles)
		if err != nil {
			return nil, err
		}
		if !identical {
			differing = append(differing, name)
		}
	}
	return differing, nil
}

// pluginFolderFiles returns the relative paths of what was written for a plugin, in order; none when folder is missing or is
// not a folder.
func pluginFolderFiles(folder string) ([]string, error) {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return nil, nil
	}
	return filesUnder(folder, isPluginFile)
}

// filesUnder returns the relative paths of the files of a folder that are selected, in order.
func filesUnder(folder string, selected func(rel string) bool) ([]string, error) {
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, err
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err == nil && selected(rel) {
			files = append(files, rel)
		}
		return err
	})
	return files, err
}

// isPluginFile tells whether a file is part of what was written for a plugin, and not of its libraries or of git.
func isPluginFile(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "node_modules" || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

func samePluginFiles(oldFolder string, oldFiles []string, newFolder string, newFiles []string) (bool, error) {
	if len(oldFiles) != len(newFiles) {
		return false, nil
	}
	for i, rel := range oldFiles {
		if newFiles[i] != rel {
			return false, nil
		}
		oldContent, err := os.ReadFile(filepath.Join(oldFolder, rel))
		if err != nil {
			return false, WrapFileInUseError(rel, err)
		}
		newContent, err := os.ReadFile(filepath.Join(newFolder, rel))
		if err != nil {
			return false, WrapFileInUseError(rel, err)
		}
		if !bytes.Equal(oldContent, newContent) {
			return false, nil
		}
	}
	return true, nil
}

func copyPluginFile(source, dest string) error {
	log.Printf("Copying file: %s to %s\n", source, dest)
	if err := EnsureDir0755(filepath.Dir(dest)); err != nil {
		return err
	}
	// the files of a git repository are read-only and could not be written over
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return WrapFileInUseError(dest, err)
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if info.IsDir() { // link to a folder inside a plugin, such as those of node_modules
		target, err := os.Readlink(source)
		if err != nil {
			return err
		}
		return os.Symlink(target, dest)
	}
	in, err := os.Open(source)
	if err != nil {
		return WrapFileInUseError(source, err)
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return WrapFileInUseError(dest, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
