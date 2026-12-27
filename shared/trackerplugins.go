package shared

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// The plugins folder of a tracker has one folder per plugin. A plugin folder holds the code of the plugin and the
// settings and files of the user, which always follow the user from one version to the next; the plugin migrates them
// if it needs to.

const (
	trackerPluginSettingsFile = "config-override.json5"
	trackerPluginInstances    = "instances"
	trackerPluginTemplates    = "templates" // those of the user, beside those delivered with the plugin
	trackerPluginsReadme      = "README.md"
	trackerPluginsPages       = "pages" // web pages of the user, not a plugin
)

// ErrTrackerPluginsCancelled is returned when the user does not say which version of the plugins to keep.
var ErrTrackerPluginsCancelled = errors.New("cancelled: the plugins to keep were not selected")

// ChooseTrackerPlugins receives the plugins that are in both the old and the new version, and returns those for which
// the old version is kept. It is called from a worker.
type ChooseTrackerPlugins func(plugins []string) (keepOld []string, err error)

// SelectOldTrackerPlugins returns the plugins for which the old version is kept. choose is called only when at least
// one plugin present in both folders differs; without choose, the new version of every plugin is kept.
func SelectOldTrackerPlugins(oldPlugins, newPlugins string, choose ChooseTrackerPlugins) ([]string, error) {
	common, differ, err := commonTrackerPlugins(oldPlugins, newPlugins)
	if err != nil {
		return nil, fmt.Errorf("comparing the plugins: %w", err)
	}
	if !differ {
		return nil, nil
	}
	if choose == nil {
		log.Printf("Keeping the new version of the plugins present in both versions: %s", strings.Join(common, ", "))
		return nil, nil
	}
	keepOld, err := choose(common)
	if err != nil {
		return nil, err
	}
	log.Printf("Plugins present in both versions: %s; old version kept for: [%s]", strings.Join(common, ", "), strings.Join(keepOld, ", "))
	return keepOld, nil
}

// CopyTrackerPlugins copies the plugins of the old version into the new one. A plugin whose code is only in the old
// version is copied whole. For a plugin whose code is in both, the settings and the templates that the new version does not
// have are copied, and the code replaces the new one only if the plugin is in keepOld.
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
		if err := copyTrackerPlugin(source, dest, keep[name]); err != nil {
			return fmt.Errorf("copying plugin %s: %w", name, err)
		}
	}
	return nil
}

func copyTrackerPlugin(source, dest string, keepOld bool) error {
	// a plugin folder can be a link to a repository; its content is what gets copied
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(dest); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if !keepOld {
			log.Printf("%s is a link; its target is left as is", dest)
			return nil
		}
		if err := os.Remove(dest); err != nil {
			return err
		}
	}
	oldCode, err := pluginFiles(source, isPluginCode)
	if err != nil {
		return err
	}
	newCode, err := pluginFiles(dest, isPluginCode)
	if err != nil {
		return err
	}

	settingsOnly := hasPluginCode(oldCode) && hasPluginCode(newCode) && !keepOld && filepath.Base(dest) != trackerPluginsPages
	if keepOld {
		// everything but the settings, including what is not loaded, such as node_modules
		others, err := pluginFiles(dest, func(rel string) bool { return !isPluginSetting(rel) })
		if err != nil {
			return err
		}
		for _, rel := range others {
			path := filepath.Join(dest, rel)
			if err := os.Remove(path); err != nil {
				return WrapFileInUseError(path, err)
			}
		}
	}
	files, err := pluginFiles(source, func(rel string) bool {
		return !settingsOnly || isPluginSetting(rel) || isAddedTemplate(rel, dest)
	})
	if err != nil {
		return err
	}
	if err := removeReplacedInstances(dest, files); err != nil {
		return err
	}
	for _, rel := range files {
		if err := copyPluginFile(filepath.Join(source, rel), filepath.Join(dest, rel)); err != nil {
			return err
		}
	}
	return nil
}

// removeReplacedInstances removes from dest the instances (competitions) that are about to be copied. An instance is
// copied as a whole: a delivered logo.svg must not remain beside the logo.png the user replaced it with.
func removeReplacedInstances(dest string, files []string) error {
	removed := map[string]bool{}
	for _, rel := range files {
		if !isPluginSetting(rel) {
			continue
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		for i, part := range parts {
			if part != trackerPluginInstances || i+2 >= len(parts) {
				continue
			}
			instance := filepath.Join(dest, filepath.Join(parts[:i+2]...))
			if !removed[instance] {
				removed[instance] = true
				if err := os.RemoveAll(instance); err != nil {
					return WrapFileInUseError(instance, err)
				}
			}
			break
		}
	}
	return nil
}

// commonTrackerPlugins returns the plugins whose code is in both folders, and whether the code of any of them differs.
func commonTrackerPlugins(oldPlugins, newPlugins string) (common []string, differ bool, err error) {
	entries, err := os.ReadDir(oldPlugins)
	if os.IsNotExist(err) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	for _, entry := range entries {
		if entry.Name() == trackerPluginsPages {
			continue
		}
		oldCode, err := pluginFolderCode(filepath.Join(oldPlugins, entry.Name()))
		if err != nil {
			return nil, false, err
		}
		newCode, err := pluginFolderCode(filepath.Join(newPlugins, entry.Name()))
		if err != nil {
			return nil, false, err
		}
		if !hasPluginCode(oldCode) || !hasPluginCode(newCode) {
			continue
		}
		common = append(common, entry.Name())
		if !differ {
			same, err := samePluginFiles(filepath.Join(oldPlugins, entry.Name()), oldCode, filepath.Join(newPlugins, entry.Name()), newCode)
			if err != nil {
				return nil, false, err
			}
			differ = !same
		}
	}
	sort.Strings(common)
	return common, differ, nil
}

// pluginFolderCode returns the files delivered with a plugin; none when folder is missing or is not a folder.
func pluginFolderCode(folder string) ([]string, error) {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return nil, nil
	}
	return pluginFiles(folder, isPluginCode)
}

// pluginFiles returns the relative paths of the files of a plugin that are selected, in order.
func pluginFiles(folder string, selected func(rel string) bool) ([]string, error) {
	root, err := filepath.EvalSymlinks(folder)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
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

// isPluginSetting tells whether a file of a plugin belongs to the user: saved settings, competitions, uploaded files.
func isPluginSetting(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, folder := range parts[:len(parts)-1] {
		switch folder {
		case "node_modules", ".git":
			return false
		case trackerPluginInstances, "files", "private", "uploads":
			return true
		}
	}
	return parts[len(parts)-1] == trackerPluginSettingsFile
}

// isAddedTemplate tells whether a file is a template that the plugin in dest does not have. One with the same name is left
// as delivered: nothing tells whether the user changed it or it is only older.
func isAddedTemplate(rel, dest string) bool {
	if !isPluginCode(rel) || !slices.Contains(strings.Split(filepath.ToSlash(filepath.Dir(rel)), "/"), trackerPluginTemplates) {
		return false
	}
	_, err := os.Stat(filepath.Join(dest, rel))
	return os.IsNotExist(err)
}

// isPluginCode tells whether a file is part of what is delivered as the plugin.
func isPluginCode(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "node_modules" || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return !isPluginSetting(rel)
}

// hasPluginCode tells whether there is something the tracker loads; a folder may hold only settings or templates.
func hasPluginCode(files []string) bool {
	for _, rel := range files {
		if ext := filepath.Ext(rel); ext == ".js" || ext == ".svelte" {
			return true
		}
	}
	return false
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
