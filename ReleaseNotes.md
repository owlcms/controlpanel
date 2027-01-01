This is a control panel for owlcms and associated modules.  It is meant to:

- Start and Stop owlcms, owlcms-tracker and owlcms-firmata
- Install updates
- Allow for multiple installations to be present at once for testing purposes, with the ability to copy data from one to another.

The control panel is installed once. It will automatically download the correct version of Java when used for the first time.


## Release Log

### 4.0.4

- Linux and Raspberry Pi: installing the control panel now also installs the `libatomic1` system library. On computers that did not have it, the Node.js 26 that the control panel downloads could not start, and so neither could the tracker.

### 4.0.3

- The **Documentation** item in the Help menu opens the documentation again; its address had changed. The link to the jury video documentation in the Replays tab was also corrected.

### 4.0.2

- OWLCMS is now correctly restarted after imports, however many are done. Once OWLCMS has started correctly, any exit other than an intentional full stop restarts it.

### 4.0.1

- When a tracker that is already running prevents the tracker of OWLCMS 70 from starting, the control panel shows which program it is and proposes to stop it, as it does for OWLCMS. If you decline, OWLCMS starts without its tracker.
- Launching a tracker from the Tracker tab asks before stopping the program that uses its port. It no longer stops the tracker of a running OWLCMS.
- Some messages showed `{0}` or `{1}` next to the information they announced

### 4.0.0

- OWLCMS 70 and later contain a tracker, which now starts and stops with OWLCMS. Node.js is installed if needed.
  - New option **Run the built-in tracker if present** in the Default Tracker Connection dialog. Each version can override it in its own Tracker Connection options.
  - A separate or remote tracker is connected in addition to the built-in one. If both use the same port, only the built-in tracker is started.
  - Update and import copy the plugins added to the built-in tracker, and their settings.
  - The Tracker tab is for separate trackers. On a new installation, it is shown once one is installed; it can be selected in the Modules menu.
- The user interface is translated. It uses the language of the computer; another one can be chosen in the new **Language** menu.
  - The language chosen in the menu is also used by the programs started from the control panel.
  - Hebrew and Arabic show the control panel in English.
- Updating a separate tracker, or importing from another version, also copies its plugins and their settings.
- When a tracker plugin is in both the old and the new version but differs, update and import ask which one to keep. The new version is selected by default; select the old version for a plugin that you modified. The settings that you saved and the files that you uploaded for the plugins are always copied. The command line asks about each plugin in turn; a batch keeps the new versions.
- The confirmation of an OWLCMS import says that the database and the settings are replaced, and manages the choice of conflicting plugins.
- Saving an installed version as ZIP leaves out the git data (`.git`, `.gitmodules`) of plugins copied from a repository.
- Java, Node.js and FFmpeg follow the installed modules: installing OWLCMS brings Java and Node.js, installing Tracker brings Node.js, installing Firmata brings Java, installing the video modules brings FFmpeg. At startup, the control panel only asks about what the installed modules need, so it no longer asks for Java when only Video is used. Node.js 22 or later is required.
- Installing Java, Node.js or FFmpeg shows two steps: the download, then the extraction, which can take much longer.
- Removing a module or one of its versions shows that the removal is in progress.
- **Check for Updates** always gives a link to all the releases, and tells when the check could not be done. It shows both a newer release and a newer prerelease when both apply.
- Each module tab announces a newer release and a newer prerelease on separate lines, each with a link to the list of releases. Prereleases are announced as long as one is installed, and alphas as long as an alpha is installed.
- The **Update** button was missing on a prerelease version when the latest release was also installed, and the reverse. It no longer proposes an alpha to a beta or release candidate.
- The window opens wider.

### 3.12.0

- **Video must be updated to 3.2.0 or later after installing this version.**
  - On Windows and Linux, with earlier Video versions, cameras that use a GPU encoder do not start with the FFmpeg installed by this version.
  - The control panel now installs FFmpeg 9.1 on Windows, Linux and macOS, and requires 9.1 as a minimum. An older copy, or a development build, is replaced the next time Video is installed or launched.

### 3.11.1
- On Linux without a display (no `DISPLAY` or `WAYLAND_DISPLAY`), or when the window cannot be created, the control panel no longer crashes with a GLFW panic. It starts the interactive command-line (`--repl`) mode instead.
- OWLCMS installs now contain `local/flags` and `local/pictures` so newly added flags and pictures are detected without restarting OWLCMS.
- OWLCMS update/import preserves custom flags and pictures while pruning unchanged distribution files from `local/`.
- The `flags` and `pictures` directories remain after migration even when they are empty.

### 3.11.0

- Installing owlcms no longer extracts the local files; the update and import process from a prior version copy the
  minimum number of files to the new version
  - css, flags, pictures, logos etc that have been added or modified are migrated
  - For templates, the process is slightly different: If a folder containing new, modified or removed templates is found, it is migrated as is
  - The same is true for age group definitions
- Migration and dry-run reports list the copied and extracted files and indicate whether modified distribution files (such as CSS) were unchanged or also changed in the new version
- Import dialog includes `<version> (extract from distribution)` to extract customizable files into `local/` without overwriting existing files

### 3.10.2

- Require an update Java version to a 25.0.5.1 as precaution.  From now on, a minimum release will be enforced.
  = Liberica is now used as Java distribution, with Temurin as fall back (Temurin did not provide a timely update for Intel architectures)

### 3.10.1

- Raspberry Pi builds now support older Bookworm operating system installs
  - From this release on, an OS-specific version will be fetched if available (i.e. there will be a Trixie release to benefit from newer libraries)

### 3.10.0

- New "tandem" option to automatically start/stop the latest locally installed tracker when OWLCMS is started/stopped

- When running on terminal (controlpanel --repl), typing "owlcms" or "tracker" switches to that mode.

- Added options to select a repository containing checkpoint .json files; if selected, OWLCMS 69 and later versions show the option to start from there.

- The control panel's own encryption key is now `~/.owlcms/controlpanel.aes`, next to `apiprotection.aes` and `auditkey.pem`. The key left by an earlier version (`~/.owlcms/key`, or the file `~/.owlcms` of 3.8.0) is moved there unchanged, so saved keys stay readable.

- OWLCMS is given a new control panel token at each launch, restarts included. The OWLCMS tab has a copy icon for it; the token is not displayed.
  - Log in to OWLCMS as `admin` with this token as the password to set the admin password, the first time or when it is forgotten.

- REPL: `secret encrypt <keyname> <value>` encrypts with the key file `~/.owlcms/<keyname>`, created on first use, so that keys given to other programs are kept apart from the control panel's own key. For example, `secret encrypt apiprotection.aes <value>` for the API keys that OWLCMS decrypts with `~/.owlcms/apiprotection.aes`.

- Starting a Control Panel while another one serves the same instance: "Stop it and continue" now leaves the running OWLCMS, Tracker and Firmata in place and the new Control Panel takes them over; Video is stopped.
  - Firmata left running by a previous Control Panel is recognized and can be stopped from the Firmata tab, as OWLCMS and Tracker already were.
  - Stopping an OWLCMS launched by this Control Panel asks OWLCMS to stop itself first, with the launch token, so that its shutdown hooks run and it exits cleanly; before, Windows terminated it outright.

- Removed the systemd-specific mode of 3.3.0 (`controlpanel-*.service` units in which the Control Panel stayed in the foreground to supervise OWLCMS). To start OWLCMS at boot on a Linux server, use a cron `@reboot` entry that runs `controlpanel --instance <name> --batch <file>` with `owlcms start` in the file.

### 3.9.0

- The separate Cameras and Replays tabs have been removed. The Video module replaces both programs.
- Update notifications are more conservative about prereleases:
  - Alpha versions are only proposed as updates to users who already run an alpha version. Users running a beta or release candidate are no longer told about the next alpha.
  - Prereleases are only proposed to users who already run a prerelease. This now also applies to the OWLCMS "Check for Updates" dialog.
  - All versions can still be installed from the release list by using "Show Prereleases".
- The "Check for Updates" menu entry now runs in the background so the window stays responsive.
- When a new control panel version is available, the download link now points to the GitHub installer for the platform (Windows, macOS Apple Silicon or Intel, Linux, Raspberry Pi). The "No Updates" dialog also links to the latest installer for the platform.
- (internal) Screen updates from background tasks (downloads, release lists, process monitoring, cleanup) are now applied safely on the display thread. This removes the "Error in Fyne call thread" warnings and possible display glitches.

### 3.8.1

- 3.8.1 Tracker installation on Windows was not putting the node executables in the correct locations.
- The control panel can now manage the keys for tracker, so there is no need to go to the OWLCMS database to store these values.
- Fixed the "default" dialogs for OWLCMS and Tracker to allow the definition of a default key.
  - Default options are applied when the versions are installed
  - Tracker and OWLCMS manage their own default keys. For normal usage, these would be set to the same value.
  - There is a "reset to default key" for the OWLCMS and for Tracker
- Shared keys per version: "Reset to Default Key" makes the version use the default key again; "Clear Key" sets no key for that version even if a default key exists. The default dialogs also have "Clear Key".

### 3.7.0

- controlpanel --repl
  - this starts a text-based interactive command loop used when running OWLCMS or tracker on a Linux server with no GUI.
  - inside you can type `owlcms help` or `tracker help` to get the commands.  The commands mirror the GUI menus.
  - controlpanel --init creates the environment same as starting the GUI.
- packaging: fix macOS camera permission issues when running from an icon as opposed to Terminal.

### 3.6.0

- Support setting the default ports prior to first install of a module
- Support installing from zip for initial install
- Raspberry installer now opens ports 80+ so OWLCMS can access them without root.
- Support for new video module, including macOS
- Fix camera detection timing out when the video module is launched from the macOS control panel.
- (internal) Code lint, macOS assumed to be dev platform.
- On macOS, check for a brew install of ffmpeg when installing the video module because it is not built-in and not supported in the one we download for Windows.

### 3.5.0

- Improve detection of already running stale instance of OWLCMS that can hold the database and prevent upgrade
- (macOS) Notarization of macOS .dmg files to allow direct DMG install
- (macOS) support brew for install and updates
- (Linux) restrict background daemon launching of owlcms to the command-line interface

- Processing of default values
  - separated global defaults from versin defaults in OWLCMS
  - local versions override the global default
  - the global default is kept unless explicitly overridden (previously the global was always hidden)
  - added capability to reach an external tracker without having to change the database



