package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"controlpanel/owlcms"
	"controlpanel/shared"
	"controlpanel/tracker"
)

func TestParseREPLInvocation(t *testing.T) {
	invocation, found, err := parseREPLInvocation([]string{"--instance", "records", "--repl"})
	if err != nil {
		t.Fatalf("parseREPLInvocation returned error: %v", err)
	}
	if !found || invocation.batchFile != "" || !invocation.interactive {
		t.Fatalf("unexpected invocation: %#v, found=%v", invocation, found)
	}
}

func TestParseREPLInvocationRejectsOldSubcommand(t *testing.T) {
	_, found, err := parseREPLInvocation([]string{"repl"})
	if !found || err == nil || !strings.Contains(err.Error(), "--repl") {
		t.Fatalf("expected --repl guidance, found=%v err=%v", found, err)
	}
}

func TestSplitREPLCommandSupportsQuotedPaths(t *testing.T) {
	args, err := splitREPLCommand(`owlcms install-zip "~/Downloads/competition build.zip" 66.0.0`)
	if err != nil {
		t.Fatalf("splitREPLCommand returned error: %v", err)
	}
	want := []string{"owlcms", "install-zip", "~/Downloads/competition build.zip", "66.0.0"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("expected %#v, got %#v", want, args)
	}
}

func TestBuildREPLModuleCommandStartUsesDefaultSelector(t *testing.T) {
	cmd, err := buildREPLModuleCommand("owlcms", "start", nil)
	if err != nil {
		t.Fatalf("buildREPLModuleCommand returned error: %v", err)
	}
	if cmd.Action != "launch" || !cmd.DaemonMode || cmd.Version != "A" || cmd.Port != "" {
		t.Fatalf("unexpected command: %#v", cmd)
	}
}

func TestOwlcmsVersionSettingsPersist(t *testing.T) {
	installDir := t.TempDir()
	versionDir := filepath.Join(installDir, "66.0.0")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatalf("create version dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "env.properties"), []byte("OWLCMS_PORT=8080\n"), 0o644); err != nil {
		t.Fatalf("write version env: %v", err)
	}
	owlcms.SetInstallDir(installDir)
	t.Cleanup(resetInstallDirsForTest)

	var output bytes.Buffer
	commands := [][]string{
		{"A", "port", "18080"},
		{"A", "tracker", "on", "wss://tracker.example.org/ws", "18443"},
		{"A", "mqtt", "on", "1884"},
	}
	for _, command := range commands {
		if handled, err := executeREPLOwlcmsSetting(command, &output); !handled || err != nil {
			t.Fatalf("execute %#v: handled=%v err=%v", command, handled, err)
		}
	}

	content, err := os.ReadFile(filepath.Join(versionDir, "env.properties"))
	if err != nil {
		t.Fatalf("read version env: %v", err)
	}
	for _, expected := range []string{
		"OWLCMS_PORT = 18080",
		"OWLCMS_VIDEODATA = wss://tracker.example.org:443/ws",
		"OWLCMS_ENABLEEMBEDDEDMQTT = true",
		"OWLCMS_MQTTPORT = 1884",
	} {
		if !strings.Contains(string(content), expected) {
			t.Errorf("expected %q in version env, got %q", expected, string(content))
		}
	}

	for _, command := range [][]string{{"A", "tracker", "off"}, {"A", "mqtt", "off"}} {
		if handled, err := executeREPLOwlcmsSetting(command, &output); !handled || err != nil {
			t.Fatalf("execute %#v: handled=%v err=%v", command, handled, err)
		}
	}
	content, err = os.ReadFile(filepath.Join(versionDir, "env.properties"))
	if err != nil {
		t.Fatalf("read disabled version env: %v", err)
	}
	if !strings.Contains(string(content), "OWLCMS_VIDEODATA = ") || !strings.Contains(string(content), "OWLCMS_ENABLEEMBEDDEDMQTT = false") {
		t.Fatalf("expected disabled settings in version env, got %q", string(content))
	}
}

func TestOwlcmsTrackerKeyThreeStates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	installDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(installDir, "66.0.0"), 0o755); err != nil {
		t.Fatalf("create version dir: %v", err)
	}
	owlcms.SetInstallDir(installDir)
	t.Cleanup(resetInstallDirsForTest)

	var output bytes.Buffer
	run := func(value string) {
		command := []string{"A", "tracker", "key", value}
		if handled, err := executeREPLOwlcmsSetting(command, &output); !handled || err != nil {
			t.Fatalf("execute %#v: handled=%v err=%v", command, handled, err)
		}
	}

	run("s3cret")
	if key, hasOwn, err := owlcms.GetOwnTrackerConnectionKeyForRelease("66.0.0"); err != nil || !hasOwn || key != "s3cret" {
		t.Fatalf("own key: key=%q hasOwn=%v err=%v", key, hasOwn, err)
	}
	run("off")
	if key, hasOwn, err := owlcms.GetOwnTrackerConnectionKeyForRelease("66.0.0"); err != nil || !hasOwn || key != "" {
		t.Fatalf("off: key=%q hasOwn=%v err=%v", key, hasOwn, err)
	}
	run("default")
	if _, hasOwn, err := owlcms.GetOwnTrackerConnectionKeyForRelease("66.0.0"); err != nil || hasOwn {
		t.Fatalf("default: hasOwn=%v err=%v", hasOwn, err)
	}
}

func TestREPLDefaultSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	owlcms.SetInstallDir(t.TempDir())
	tracker.SetInstallDir(t.TempDir())
	t.Cleanup(resetInstallDirsForTest)

	var output bytes.Buffer
	owlcmsCommands := [][]string{
		{"default", "tracker", "on", "wss://tracker.example.org/ws", "18443"},
		{"default", "tracker", "key", "s3cret"},
	}
	for _, command := range owlcmsCommands {
		if handled, err := executeREPLOwlcmsSetting(command, &output); !handled || err != nil {
			t.Fatalf("execute %#v: handled=%v err=%v", command, handled, err)
		}
	}
	if url, port, enabled := owlcms.GetTrackerConnectionSettings(); url != "wss://tracker.example.org/ws" || port != "443" || !enabled {
		t.Fatalf("default connection = %q %q %v", url, port, enabled)
	}
	if key, _ := owlcms.GetDefaultTrackerConnectionKey(); key != "s3cret" {
		t.Fatalf("default owlcms key = %q", key)
	}
	if handled, err := executeREPLOwlcmsSetting([]string{"default", "tracker", "off"}, &output); !handled || err != nil {
		t.Fatalf("default off: handled=%v err=%v", handled, err)
	}
	if url, _, enabled := owlcms.GetTrackerConnectionSettings(); url != "wss://tracker.example.org/ws" || enabled {
		t.Fatalf("off must keep URL and disable: %q %v", url, enabled)
	}

	for _, command := range [][]string{{"default", "key", "fallback"}, {"default", "new-versions", "off"}} {
		if handled, err := executeREPLTrackerSetting(command, &output); !handled || err != nil {
			t.Fatalf("execute %#v: handled=%v err=%v", command, handled, err)
		}
	}
	if key, _ := tracker.GetDefaultSharedKey(); key != "fallback" {
		t.Fatalf("default tracker key = %q", key)
	}
	if tracker.GetDefaultSharedKeyEnabled() {
		t.Fatalf("new-versions off must disable copying the default key")
	}
}

func TestBuildREPLModuleCommandDuplicateUsesSelector(t *testing.T) {
	cmd, err := buildREPLModuleCommand("tracker", "duplicate", []string{"B", "practice"})
	if err != nil {
		t.Fatalf("buildREPLModuleCommand returned error: %v", err)
	}
	if cmd.Action != "duplicate" || cmd.FromVersion != "B" || cmd.DuplicateName != "practice" {
		t.Fatalf("unexpected command: %#v", cmd)
	}
}

func TestBuildREPLModuleCommandUpdateSelectorDefaultsReleaseToLatest(t *testing.T) {
	cmd, err := buildREPLModuleCommand("owlcms", "update", []string{"A"})
	if err != nil {
		t.Fatalf("buildREPLModuleCommand returned error: %v", err)
	}
	if cmd.Action != "update" || cmd.Version != "A" || cmd.UpdateTo != "latest" {
		t.Fatalf("unexpected command: %#v", cmd)
	}
}

func TestREPLPromptUsesStartupSelectedInstance(t *testing.T) {
	t.Setenv("CONTROLPANEL_INSTANCE", "records")
	if got := (replSession{}).prompt(); got != "controlpanel[records]> " {
		t.Fatalf("expected records prompt, got %q", got)
	}
}

func TestREPLDefaultModule(t *testing.T) {
	t.Setenv("CONTROLPANEL_INSTANCE", "")
	var output bytes.Buffer
	session := &replSession{}
	run := func(line string) {
		t.Helper()
		if _, err := executeREPLLine(line, session, &output); err != nil {
			t.Fatalf("%q returned error: %v", line, err)
		}
	}

	run("owlcms")
	if session.module != "owlcms" || session.prompt() != "controlpanel owlcms> " {
		t.Fatalf("expected owlcms default, got %q / %q", session.module, session.prompt())
	}
	run("help")
	if !strings.Contains(output.String(), "OWLCMS commands:") {
		t.Fatalf("help should apply to the default module, got %q", output.String())
	}

	output.Reset()
	run("tracker help")
	if session.module != "owlcms" || !strings.Contains(output.String(), "Tracker commands:") {
		t.Fatalf("tracker with arguments must not change the default, got %q / %q", session.module, output.String())
	}

	run("tracker")
	if session.module != "tracker" {
		t.Fatalf("expected tracker default, got %q", session.module)
	}
	output.Reset()
	run("help")
	if !strings.Contains(output.String(), "Tracker commands:") {
		t.Fatalf("help should apply to the tracker default, got %q", output.String())
	}
	output.Reset()
	run("context")
	if !strings.Contains(output.String(), "instance:") {
		t.Fatalf("context must stay global, got %q", output.String())
	}
}

func TestREPLCommandChangesVersions(t *testing.T) {
	for _, action := range []string{"install", "install-zip", "update", "rename", "duplicate", "remove"} {
		if !replCommandChangesVersions(action) {
			t.Errorf("expected %q to refresh the version list", action)
		}
	}
	for _, action := range []string{"list", "launch", "stop", "status", "create-zip", "import"} {
		if replCommandChangesVersions(action) {
			t.Errorf("expected %q not to refresh the version list", action)
		}
	}
}

func TestREPLSelectorLabelsUseSpreadsheetOrder(t *testing.T) {
	for index, want := range []string{"A", "Z", "AA", "AB"} {
		actualIndex := []int{0, 25, 26, 27}[index]
		if got := replVersionSelector(actualIndex); got != want {
			t.Errorf("selector %d: expected %q, got %q", actualIndex, want, got)
		}
		if got, ok := replSelectorIndex(want); !ok || got != actualIndex {
			t.Errorf("index %q: expected %d, got %d (ok=%v)", want, actualIndex, got, ok)
		}
	}
}

func TestBatchStopsAtFirstCommandError(t *testing.T) {
	var output bytes.Buffer
	err := runREPL(replInvocation{batchFile: "-"}, replSession{}, strings.NewReader("# setup\nunknown\ncontext\n"), &output, &output)
	if err == nil || !strings.Contains(err.Error(), "batch line 2") {
		t.Fatalf("expected line 2 batch error, got %v", err)
	}
}

func TestInteractiveREPLPrintsPromptBeforeCommands(t *testing.T) {
	var output bytes.Buffer
	err := runREPL(replInvocation{interactive: true}, replSession{}, strings.NewReader("help\nexit\n"), &output, &output)
	if err != nil {
		t.Fatalf("runREPL returned error: %v", err)
	}
	if !strings.HasPrefix(output.String(), "controlpanel> ") {
		t.Fatalf("expected output to start with prompt, got %q", output.String())
	}
}

func TestREPLHelpPointsToModuleHelp(t *testing.T) {
	var output bytes.Buffer
	_, err := executeREPLLine("help", &replSession{}, &output)
	if err != nil {
		t.Fatalf("help returned error: %v", err)
	}
	if !strings.Contains(output.String(), "owlcms help") || !strings.Contains(output.String(), "tracker help") {
		t.Fatalf("expected module help directions, got %q", output.String())
	}
}

func TestREPLSecretEncrypt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	var output bytes.Buffer
	if _, err := executeREPLLine("secret encrypt apiprotection.aes s3cret", &replSession{}, &output); err != nil {
		t.Fatalf("secret encrypt returned error: %v", err)
	}
	encrypted := strings.TrimSpace(output.String())
	if !strings.HasPrefix(encrypted, "enc:v1:") || strings.Contains(encrypted, "s3cret") {
		t.Fatalf("unexpected encrypted value %q", encrypted)
	}
	namedKey := filepath.Join(home, ".owlcms", "apiprotection.aes")
	info, err := os.Stat(namedKey)
	if err != nil {
		t.Fatalf("named key not created: %v", err)
	}
	if os.PathSeparator == '/' && info.Mode().Perm() != 0o600 {
		t.Fatalf("named key permissions = %v, want 0600", info.Mode().Perm())
	}
	installationKey := filepath.Join(home, ".owlcms", "controlpanel.aes")
	if _, err := os.Stat(installationKey); !os.IsNotExist(err) {
		t.Fatalf("secret encrypt must not create the control panel key, stat err = %v", err)
	}

	// the value decrypts only with the named key
	if _, err := shared.DecryptSecret(encrypted); err == nil {
		t.Fatalf("value must not decrypt without the named key")
	}
	data, err := os.ReadFile(namedKey)
	if err != nil {
		t.Fatalf("read named key: %v", err)
	}
	if err := os.WriteFile(installationKey, data, 0o600); err != nil {
		t.Fatalf("copy named key: %v", err)
	}
	if plain, err := shared.DecryptSecret(encrypted); err != nil || plain != "s3cret" {
		t.Fatalf("decrypt = %q, %v", plain, err)
	}

	for _, command := range []string{"secret encrypt", "secret encrypt s3cret", "secret encrypt apiprotection.aes ''",
		"secret encrypt key s3cret", "secret encrypt controlpanel.aes s3cret", "secret encrypt ../escape s3cret",
		"secret encrypt .hidden s3cret",
		"secret decrypt apiprotection.aes x"} {
		if _, err := executeREPLLine(command, &replSession{}, &output); err == nil {
			t.Fatalf("%q must be rejected", command)
		}
	}
}

func TestREPLHelpRejectsCommandArgument(t *testing.T) {
	var output bytes.Buffer
	_, err := executeREPLLine("help tracker", &replSession{}, &output)
	if err == nil || !strings.Contains(err.Error(), "tracker help") {
		t.Fatalf("expected tracker help guidance, got %v", err)
	}
}

func TestREPLModuleHelpIsSeparated(t *testing.T) {
	for _, test := range []struct {
		command   string
		want      string
		doNotWant string
	}{
		{command: "owlcms help", want: "OWLCMS commands:", doNotWant: "Tracker commands:"},
		{command: "tracker help", want: "Tracker commands:", doNotWant: "OWLCMS commands:"},
	} {
		var output bytes.Buffer
		if _, err := executeREPLLine(test.command, &replSession{}, &output); err != nil {
			t.Fatalf("%s returned error: %v", test.command, err)
		}
		if !strings.Contains(output.String(), test.want) || strings.Contains(output.String(), test.doNotWant) {
			t.Fatalf("unexpected %s output: %q", test.command, output.String())
		}
	}
}

func TestImportAsksAboutEachTrackerPlugin(t *testing.T) {
	for name, tc := range map[string]struct {
		invocation replInvocation
		input      string
		obs, books string
		wantOutput string
	}{
		"one of each":      {replInvocation{interactive: true}, "tracker import 4.0.0 4.1.0\nwhat\nno\n\nexit\n", "old", "new", "OBS: use the new version? [Y/n] books: use the new version? [Y/n] tracker "},
		"end of the input": {replInvocation{interactive: true}, "tracker import 4.0.0 4.1.0\nn\n", "new", "new", "cancelled"},
		"batch":            {replInvocation{batchFile: "-"}, "tracker import 4.0.0 4.1.0\ncontext\n", "new", "new", "new version kept with the old settings: OBS, books\n"},
	} {
		t.Run(name, func(t *testing.T) {
			installDir := t.TempDir()
			t.Setenv("CONTROLPANEL_INSTALLDIR", t.TempDir())
			t.Setenv("TRACKER_INSTALLDIR", installDir)
			tracker.SetInstallDir(installDir)
			t.Cleanup(resetInstallDirsForTest)
			plugin := func(version, name string) string {
				return filepath.Join(installDir, version, "plugins", name, "config.js")
			}
			for version, content := range map[string]string{"4.0.0": "old", "4.1.0": "new"} {
				for _, name := range []string{"OBS", "books", "same"} {
					content := content
					if name == "same" {
						content = "same"
					}
					if err := os.MkdirAll(filepath.Dir(plugin(version, name)), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(plugin(version, name), []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}

			var output bytes.Buffer
			if err := runREPL(tc.invocation, replSession{}, strings.NewReader(tc.input), &output, &output); err != nil {
				t.Fatalf("%v\n%s", err, output.String())
			}
			if !strings.Contains(output.String(), tc.wantOutput) {
				t.Fatalf("%q not in\n%s", tc.wantOutput, output.String())
			}
			for name, want := range map[string]string{"OBS": tc.obs, "books": tc.books} {
				if got, err := os.ReadFile(plugin("4.1.0", name)); err != nil || string(got) != want {
					t.Errorf("%s: got %q %v, want %q\n%s", name, got, err, want, output.String())
				}
			}
		})
	}
}
