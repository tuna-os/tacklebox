package purefs

import (
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/tuna-os/tacklebox/internal/oci"
)

// EnsureLiveUser bakes a passwordless live user into the rootfs tree —
// tacklebox's distro-agnostic replacement for livesys-scripts (absent on
// EL10/openSUSE/GNOME OS images; dakota-iso creates the user manually for
// the same reason). Running at authoring time instead of boot time means
// the account exists in the squash itself: display-manager autologin
// (written by the recipe's live_customize desktop adapter) works on first
// boot with no boot-time service dependency.
//
// Pure tree surgery — the same code runs in CI and in the browser build.
func EnsureLiveUser(root *oci.Node, store oci.BlobStore, name string, uid int) error {
	if n := lookupEtc(root, "passwd"); n != nil {
		if content, err := readFile(store, n); err == nil && strings.Contains(content, "\n"+name+":") {
			return nil // already present (image ships its own live user)
		}
	}

	home := "/var/home/" + name
	if root.Lookup("var/home") == nil && root.Lookup("home") != nil {
		home = "/home/" + name
	}

	edits := []struct{ file, line string }{
		{"passwd", fmt.Sprintf("%s:x:%d:%d:Live User:%s:/bin/bash", name, uid, uid, home)},
		// Empty password field: passwordless login permitted (dakota's
		// `passwd --delete liveuser` equivalent).
		{"shadow", name + "::20000:0:99999:7:::"},
		{"group", fmt.Sprintf("%s:x:%d:", name, uid)},
		{"gshadow", name + ":!::"},
	}
	for _, e := range edits {
		n := lookupEtc(root, e.file)
		if n == nil {
			if e.file == "gshadow" {
				continue // optional on some distros
			}
			return fmt.Errorf("no /etc/%s in rootfs", e.file)
		}
		content, err := readFile(store, n)
		if err != nil {
			return fmt.Errorf("read /etc/%s: %w", e.file, err)
		}
		if !strings.HasSuffix(content, "\n") && content != "" {
			content += "\n"
		}
		content += e.line + "\n"
		ref, size, err := store.Put(strings.NewReader(content))
		if err != nil {
			return fmt.Errorf("store /etc/%s: %w", e.file, err)
		}
		n.Ref = ref
		n.Size = size
	}

	// Home directory (mode 0700, owned by the user), seeded from /etc/skel.
	parts := strings.Split(strings.TrimPrefix(home, "/"), "/")
	dir := root
	for _, p := range parts[:len(parts)-1] {
		c, ok := dir.Children[p]
		if !ok || c.Type != oci.TypeDir {
			c = &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
			dir.Children[p] = c
		}
		dir = c
	}
	userHome := &oci.Node{Type: oci.TypeDir, Mode: 0o700, UID: uid, GID: uid, Children: map[string]*oci.Node{}}
	dir.Children[parts[len(parts)-1]] = userHome
	if skel := root.Lookup("etc/skel"); skel != nil && skel.Type == oci.TypeDir {
		copySkel(root, skel, userHome, uid)
	}
	return nil
}

// lookupEtc returns /etc/name as a node that the caller may edit.
func lookupEtc(root *oci.Node, name string) *oci.Node {
	return ownFile(root, "etc/"+name)
}

// ownFile returns the regular file at p as a node that the caller may edit, or
// nil. A hardlink (ostree-packed images) is first replaced by its own copy of
// the file, so the edit does not reach the object that it linked to.
func ownFile(root *oci.Node, p string) *oci.Node {
	n := root.File(p)
	if n == nil {
		return nil
	}
	if dir := root.Lookup(path.Dir(p)); dir.Children[path.Base(p)] != n {
		own := *n
		n = &own
		dir.Children[path.Base(p)] = n
	}
	return n
}

func readFile(store oci.BlobStore, n *oci.Node) (string, error) {
	r, err := store.Open(n.Ref)
	if err != nil {
		return "", err
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	return string(b), err
}

func copySkel(root, skel, dst *oci.Node, uid int) {
	for name, c := range skel.Children {
		if c.Type == oci.TypeHardlink {
			if c = root.File(c.Target); c == nil {
				continue
			}
		}
		switch c.Type {
		case oci.TypeDir:
			nd := &oci.Node{Type: oci.TypeDir, Mode: c.Mode, UID: uid, GID: uid, Children: map[string]*oci.Node{}}
			dst.Children[name] = nd
			copySkel(root, c, nd, uid)
		case oci.TypeFile:
			dst.Children[name] = &oci.Node{Type: oci.TypeFile, Mode: c.Mode, UID: uid, GID: uid, Ref: c.Ref, Size: c.Size}
		case oci.TypeSymlink:
			dst.Children[name] = &oci.Node{Type: oci.TypeSymlink, Mode: c.Mode, UID: uid, GID: uid, Target: c.Target}
		}
	}
}

// EnsureAutologin writes display-manager autologin and enables the DM as
// pure tree surgery — the WASM/pure-Go sibling of src/live/baseline.sh's
// write_gdm/write_sddm/write_greetd/write_lightdm + enable_dm.
//
// The browser build can't exec useradd/systemctl, and the per-variant
// live-overlay artifact that normally grafts autologin in only exists for
// a few variants (tuna-os/live-overlay:yellowfin-*). Without this, every
// other browser-built ISO ships EnsureLiveUser's passwordless liveuser but
// no autologin, so it boots straight into a GDM/SDDM greeter that accepts
// no blank password — an unenterable live session (observed: sailfin-gnome).
//
// desktop is DetectDesktop's result; user is the passwordless live user
// EnsureLiveUser baked. Overwrite (not merge) semantics mirror baseline.sh,
// and every write is idempotent, so running this after an overlay already
// applied the same config is harmless. Runs unconditionally — never folded
// into EnsureLiveUser, whose early-return would skip it for images that
// ship their own live user.
func EnsureAutologin(root *oci.Node, store oci.BlobStore, desktop, user string) error {
	if desktop == "" || desktop == "none" {
		return nil // no desktop detected — appliance/server base, no DM
	}
	// If the image already has active autologin for this desktop, leave it:
	// that's the yellowfin live-overlay case, where the recipe's live_customize
	// wrote a richer config (installer autostart, session tweaks) we must not
	// clobber. Mirrors EnsureLiveUser's "image ships its own live user" skip.
	// Absent (sailfin, non-tuna bases) we fall through and configure it.
	if dmAutologinActive(root, store, desktop) {
		return nil
	}
	switch desktop {
	case "gnome":
		if err := writeGDM(root, store, user); err != nil {
			return err
		}
		if !enableDM(root, "gdm.service") {
			enableDM(root, "gdm3.service")
		}
	case "kde":
		if err := writeSDDM(root, store, user); err != nil {
			return err
		}
		// Prefer PlasmaLogin where present (see kdeDMUnit), falling back the
		// same way the gnome arm falls back from gdm to gdm3.
		if !enableDM(root, kdeDMUnit(root)) {
			enableDM(root, "sddm.service")
		}
	case "niri":
		if err := writeGreetd(root, store, user, "niri-session"); err != nil {
			return err
		}
		enableDM(root, "greetd.service")
	case "cosmic":
		if err := writeGreetd(root, store, user, "cosmic-session"); err != nil {
			return err
		}
		enableDM(root, "greetd.service")
	case "xfce":
		// Gate the Wayland session on a *compositor binary*, not on the
		// packaged session file: several bases ship
		// usr/share/wayland-sessions/xfce-wayland.desktop with nothing behind
		// it, and startxfce4 --wayland then dies with "Please either install
		// labwc or specify another compositor as argument" onto a black
		// screen (tunaOS#833). startxfce4 only autodiscovers labwc/wayfire,
		// so name the compositor explicitly when we do have one.
		//
		// xfwl4 first: it is what the EL10 xfce manifest installs, and
		// tunaOS run 30191933429 shows `startxfce4 --wayland xfwl4` really
		// does launch it (xfwl4 came up on renderD128 and created wayland-1
		// before panicking on missing xfwm4 theme data). A previous revision
		// excluded xfwl4 on the theory that startxfce4 appends no startup
		// command to a named compositor; that was not borne out, and the
		// exclusion was strictly worse, since the fallback is an X11 session
		// those bases do not ship.
		session := "startxfce4"
		for _, comp := range []string{"xfwl4", "labwc", "wayfire"} {
			if binInTree(root, comp) {
				session = "dbus-run-session startxfce4 --wayland " + comp
				break
			}
		}
		if err := writeLightDM(root, store, user); err != nil {
			return err
		}
		if err := writeGreetd(root, store, user, session); err != nil {
			return err
		}
		if err := writeGDM(root, store, user); err != nil {
			return err
		}
		if !enableDM(root, "lightdm.service") && !enableDM(root, "greetd.service") {
			enableDM(root, "gdm.service")
		}
	default:
		return nil // no desktop detected — appliance/server base, no DM
	}

	// Keep the passwordless live user from being locked out: disable the
	// desktop's screen locker / idle-lock. Without this the session locks
	// after a few minutes idle and the blank password can't unlock it — the
	// exact lockout autologin just fixed at the greeter.
	if err := disableScreenLock(root, store, desktop); err != nil {
		return err
	}

	// Live niceties baseline.sh also applies (best-effort, pure FS): bring
	// networking up on images that ship it disabled, and never sleep/suspend
	// mid-install.
	if p := unitPath(root, "NetworkManager.service"); p != "" {
		symlinkNode(root, "/etc/systemd/system/multi-user.target.wants/NetworkManager.service", p)
	}
	for _, t := range []string{"sleep.target", "suspend.target", "hibernate.target", "hybrid-sleep.target"} {
		symlinkNode(root, "/etc/systemd/system/"+t, "/dev/null")
	}
	return nil
}

func writeGDM(root *oci.Node, store oci.BlobStore, user string) error {
	body := "[daemon]\nAutomaticLoginEnable=True\nAutomaticLogin=" + user + "\n"
	if err := writeFileNode(root, store, "/etc/gdm/custom.conf", body, 0o644); err != nil {
		return err
	}
	// Debian/Ubuntu ship GDM config under /etc/gdm3. Ubuntu reads
	// custom.conf; Debian builds gdm3 with -Dcustom-conf=/etc/gdm3/daemon.conf
	// (debian/rules) and never reads custom.conf, so an image that ships
	// daemon.conf needs the autologin keys there too.
	if root.Lookup("etc/gdm3") != nil {
		if err := writeFileNode(root, store, "/etc/gdm3/custom.conf", body, 0o644); err != nil {
			return err
		}
		if daemon := readIfFile(root, store, "etc/gdm3/daemon.conf"); daemon != "" {
			return writeFileNode(root, store, "/etc/gdm3/daemon.conf", withGDMAutologin(daemon, user), 0o644)
		}
	}
	return nil
}

// withGDMAutologin returns conf with AutomaticLoginEnable/AutomaticLogin set
// in its [daemon] section, keeping every other line. Debian's daemon.conf is a
// commented template that other builds also edit, so it is merged, not replaced.
func withGDMAutologin(conf, user string) string {
	keys := []string{"AutomaticLoginEnable=True", "AutomaticLogin=" + user}
	var out []string
	inDaemon, placed := false, false
	for _, ln := range strings.Split(strings.TrimRight(conf, "\n"), "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") {
			inDaemon = t == "[daemon]"
			out = append(out, ln)
			if inDaemon && !placed {
				out = append(out, keys...)
				placed = true
			}
			continue
		}
		if inDaemon {
			if k := strings.TrimSpace(strings.SplitN(t, "=", 2)[0]); k == "AutomaticLoginEnable" || k == "AutomaticLogin" {
				continue
			}
		}
		out = append(out, ln)
	}
	if !placed {
		out = append(out, "[daemon]")
		out = append(out, keys...)
	}
	return strings.Join(out, "\n") + "\n"
}

// kdeDMUnit reports which display-manager unit this image actually uses for
// KDE. Plasma 6.6 renamed SDDM to PlasmaLogin: EL10 ships plasmalogin.service
// (package plasma-login-manager) reading /etc/plasmalogin.conf.d, while
// Fedora/Debian/Ubuntu still ship sddm.service reading /etc/sddm.conf.d.
// Images can carry both — plasma-login-manager does not Obsolete sddm — and
// there PlasmaLogin wins, because its scriptlet claims display-manager.service
// first. Defaults to sddm when neither unit is present, leaving behaviour on
// trees without either unchanged.
//
// The rename lands mid-stream rather than at a release boundary — yellowfin:kde
// carried sddm on 2026-07-19 and plasmalogin by 07-22 — so which unit an image
// has is a property of when it was built, not of its base. That is why this
// detects rather than assumes, and why getting it wrong is silent: the ISO
// boots to a password prompt that no blank password satisfies (tunaOS#833).
func kdeDMUnit(root *oci.Node) string {
	if unitPath(root, "plasmalogin.service") != "" {
		return "plasmalogin.service"
	}
	return "sddm.service"
}

// writeSDDM writes KDE autologin for whichever of SDDM / PlasmaLogin the image
// ships — both, when it ships both. They share the [Autologin] schema, so the
// config carries over verbatim; PlasmaLogin is Wayland-only and has no
// equivalent of SDDM's [General] DisplayServer / CompositorCommand, so those
// stay sddm-only rather than being emitted as keys it would ignore.
//
// Writing only /etc/sddm.conf.d on an EL10 image is precisely the bug that
// left the KDE live ISO sitting at a password prompt (tunaOS installer-smoke
// run 29914643652): the file landed in a directory nothing reads.
func writeSDDM(root *oci.Node, store oci.BlobStore, user string) error {
	session := "plasma"
	if root.Lookup("usr/share/wayland-sessions/plasmawayland.desktop") != nil &&
		root.Lookup("usr/share/wayland-sessions/plasma.desktop") == nil {
		session = "plasmawayland"
	}
	autologin := "[Autologin]\nUser=" + user + "\nSession=" + session + "\nRelogin=false\n"
	sddmBody := "[General]\nDisplayServer=wayland\nCompositorCommand=kwin_wayland --no-lockscreen\n\n" + autologin

	wrote := false
	if unitPath(root, "plasmalogin.service") != "" {
		if err := writeFileNode(root, store,
			"/etc/plasmalogin.conf.d/tbox-live-autologin.conf", autologin, 0o644); err != nil {
			return err
		}
		wrote = true
	}
	if unitPath(root, "sddm.service") != "" {
		if err := writeFileNode(root, store,
			"/etc/sddm.conf.d/tbox-live-autologin.conf", sddmBody, 0o644); err != nil {
			return err
		}
		wrote = true
	}
	if wrote {
		return nil
	}
	// Neither unit present (unusual for a KDE tree) — keep the historical
	// behaviour rather than silently writing nothing at all.
	return writeFileNode(root, store, "/etc/sddm.conf.d/tbox-live-autologin.conf", sddmBody, 0o644)
}

func writeGreetd(root *oci.Node, store oci.BlobStore, user, cmd string) error {
	body := "[terminal]\nvt = 1\n\n" +
		"[default_session]\nuser = \"" + user + "\"\ncommand = \"" + cmd + "\"\n\n" +
		"[initial_session]\nuser = \"" + user + "\"\ncommand = \"" + cmd + "\"\n"
	return writeFileNode(root, store, "/etc/greetd/config.toml", body, 0o644)
}

func writeLightDM(root *oci.Node, store oci.BlobStore, user string) error {
	body := "[Seat:*]\nautologin-user=" + user + "\nautologin-user-timeout=0\n"
	if err := writeFileNode(root, store, "/etc/lightdm/lightdm.conf.d/50-tbox-live-autologin.conf", body, 0o644); err != nil {
		return err
	}
	// LightDM refuses to autologin a user who isn't in the autologin group.
	return addUserToGroup(root, store, "autologin", user)
}

// enableDM mirrors baseline.sh's enable_dm: alias display-manager.service,
// pull the unit into graphical.target (what `systemctl enable` produces),
// and make graphical.target the default. Returns false if the unit isn't in
// the image so callers can fall through to an alternative DM.
func enableDM(root *oci.Node, unit string) bool {
	up := unitPath(root, unit)
	if up == "" {
		return false
	}
	symlinkNode(root, "/etc/systemd/system/display-manager.service", up)
	symlinkNode(root, "/etc/systemd/system/graphical.target.wants/"+unit, up)
	gt := unitPath(root, "graphical.target")
	if gt == "" {
		gt = "/usr/lib/systemd/system/graphical.target"
	}
	symlinkNode(root, "/etc/systemd/system/default.target", gt)
	return true
}

// unitPath returns the absolute path of a systemd unit in the image tree, or
// "" if absent. /lib is a symlink to /usr/lib on usr-merged distros, so a
// direct tree Lookup of "lib/..." won't resolve — usr/lib and etc cover it.
func unitPath(root *oci.Node, unit string) string {
	for _, base := range []string{"usr/lib/systemd/system", "etc/systemd/system", "lib/systemd/system"} {
		if root.Lookup(base+"/"+unit) != nil {
			return "/" + base + "/" + unit
		}
	}
	return ""
}

// binInTree is the tree-surgery equivalent of `command -v`: true if the named
// executable exists on the image's PATH. /bin and /sbin are symlinks to their
// /usr counterparts on usr-merged distros, so a Lookup of "bin/..." would not
// resolve — the usr/ paths are the ones that matter.
func binInTree(root *oci.Node, name string) bool {
	for _, dir := range []string{"usr/bin", "usr/sbin", "usr/local/bin"} {
		if root.Lookup(dir+"/"+name) != nil {
			return true
		}
	}
	return false
}

// addUserToGroup ensures group exists and lists user as a member, editing
// /etc/group in place. Idempotent: a re-run neither duplicates the member nor
// re-creates the group.
func addUserToGroup(root *oci.Node, store oci.BlobStore, group, user string) error {
	n := lookupEtc(root, "group")
	if n == nil {
		return nil // no /etc/group on this base — nothing to join
	}
	content, err := readFile(store, n)
	if err != nil {
		return fmt.Errorf("read /etc/group: %w", err)
	}
	trailing := strings.HasSuffix(content, "\n")
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	found := false
	maxGID := 0
	for i, line := range lines {
		if line == "" {
			continue
		}
		f := strings.Split(line, ":")
		if len(f) < 3 {
			continue
		}
		if g, err := strconv.Atoi(f[2]); err == nil && g < 65000 && g > maxGID {
			maxGID = g
		}
		if f[0] != group {
			continue
		}
		found = true
		var members []string
		if len(f) >= 4 && f[3] != "" {
			members = strings.Split(f[3], ",")
		}
		for _, m := range members {
			if m == user {
				return nil // already a member — no change, no re-store
			}
		}
		members = append(members, user)
		for len(f) < 4 {
			f = append(f, "")
		}
		f[3] = strings.Join(members, ",")
		lines[i] = strings.Join(f, ":")
	}
	if !found {
		lines = append(lines, fmt.Sprintf("%s:x:%d:%s", group, maxGID+1, user))
	}
	out := strings.Join(lines, "\n")
	if trailing {
		out += "\n"
	}
	ref, size, err := store.Put(strings.NewReader(out))
	if err != nil {
		return fmt.Errorf("store /etc/group: %w", err)
	}
	n.Ref, n.Size = ref, size
	return nil
}

// ensureDir walks/creates the directory chain for p and returns the leaf.
func ensureDir(root *oci.Node, dir string) *oci.Node {
	cur := root
	for _, p := range strings.Split(strings.Trim(dir, "/"), "/") {
		if p == "" {
			continue
		}
		c, ok := cur.Children[p]
		if !ok || c.Type != oci.TypeDir {
			c = &oci.Node{Type: oci.TypeDir, Mode: 0o755, Children: map[string]*oci.Node{}}
			cur.Children[p] = c
		}
		if c.Children == nil {
			c.Children = map[string]*oci.Node{}
		}
		cur = c
	}
	return cur
}

func writeFileNode(root *oci.Node, store oci.BlobStore, p, content string, mode int64) error {
	ref, size, err := store.Put(strings.NewReader(content))
	if err != nil {
		return fmt.Errorf("store %s: %w", p, err)
	}
	dir := ensureDir(root, path.Dir(p))
	dir.Children[path.Base(p)] = &oci.Node{Type: oci.TypeFile, Mode: mode, Ref: ref, Size: size}
	return nil
}

func symlinkNode(root *oci.Node, p, target string) {
	dir := ensureDir(root, path.Dir(p))
	dir.Children[path.Base(p)] = &oci.Node{Type: oci.TypeSymlink, Mode: 0o777, Target: target}
}

// disableScreenLock stops the live session locking the screen or idling out —
// critical because the live user is passwordless, so an idle lock strands them
// exactly as the greeter did before autologin. Mirrors the recipe's desktop
// adapters (tunaos live-iso/common/src/desktop-*.sh), all pure files except
// GNOME: its adapter compiles a gschema override (glib-compile-schemas, which
// the WASM path can't run), so here a login-time gsettings autostart does the
// same job file-only.
func disableScreenLock(root *oci.Node, store oci.BlobStore, desktop string) error {
	switch desktop {
	case "gnome":
		script := "#!/bin/sh\n" +
			"# TunaOS live: keep the passwordless session unlocked.\n" +
			"gsettings set org.gnome.desktop.screensaver lock-enabled false 2>/dev/null || true\n" +
			"gsettings set org.gnome.desktop.session idle-delay 0 2>/dev/null || true\n" +
			"gsettings set org.gnome.settings-daemon.plugins.power sleep-inactive-ac-type nothing 2>/dev/null || true\n" +
			"gsettings set org.gnome.settings-daemon.plugins.power sleep-inactive-battery-type nothing 2>/dev/null || true\n"
		if err := writeFileNode(root, store, "/usr/lib/tunaos/live-nolock.sh", script, 0o755); err != nil {
			return err
		}
		entry := "[Desktop Entry]\nType=Application\nName=TunaOS Live: disable screen lock\n" +
			"Exec=/usr/lib/tunaos/live-nolock.sh\nX-GNOME-Autostart-enabled=true\nNoDisplay=true\nOnlyShowIn=GNOME;\n"
		return writeFileNode(root, store, "/etc/xdg/autostart/tunaos-live-nolock.desktop", entry, 0o644)
	case "kde":
		if err := writeFileNode(root, store, "/etc/xdg/kscreenlockerrc",
			"[Daemon]\nAutolock=false\nLockOnResume=false\n", 0o644); err != nil {
			return err
		}
		return writeFileNode(root, store, "/etc/xdg/powermanagementprofilesrc",
			"[AC][SuspendSession]\nidleTime=0\nsuspendType=0\n\n"+
				"[Battery][SuspendSession]\nidleTime=0\nsuspendType=0\n\n"+
				"[LowBattery][SuspendSession]\nidleTime=0\nsuspendType=0\n", 0o644)
	case "cosmic":
		return writeFileNode(root, store, "/etc/xdg/cosmic-settings-daemon.override",
			"[power]\nauto_suspend = false\nauto_suspend_on_battery = false\nscreen_blank = 0\nscreen_lock = false\n", 0o644)
	case "xfce":
		return writeFileNode(root, store, "/etc/xdg/xfce4/xfconf/xfce-perchannel-xml/xfce4-screensaver.xml",
			"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"+
				"<channel name=\"xfce4-screensaver\" version=\"1.0\">\n"+
				"  <property name=\"saver\" type=\"empty\">\n    <property name=\"enabled\" type=\"bool\" value=\"false\"/>\n  </property>\n"+
				"  <property name=\"lock\" type=\"empty\">\n    <property name=\"enabled\" type=\"bool\" value=\"false\"/>\n  </property>\n"+
				"</channel>\n", 0o644)
	case "niri":
		return writeFileNode(root, store, "/etc/xdg/niri-session.override",
			"[idle]\ninhibit-when-fullscreen = false\n", 0o644)
	}
	return nil
}

// dmAutologinActive reports whether the image already has active autologin
// configured for desktop — true for the yellowfin live-overlay (recipe
// live_customize already ran), false for a bare base (sailfin, non-tuna).
func dmAutologinActive(root *oci.Node, store oci.BlobStore, desktop string) bool {
	gdm := func() bool {
		on := func(l string) bool { return strings.ReplaceAll(l, " ", "") == "AutomaticLoginEnable=True" }
		return hasActiveLine(readIfFile(root, store, "etc/gdm/custom.conf"), on) ||
			hasActiveLine(readIfFile(root, store, "etc/gdm3/custom.conf"), on) ||
			hasActiveLine(readIfFile(root, store, "etc/gdm3/daemon.conf"), on)
	}
	// Both SDDM and PlasmaLogin (Plasma 6.6's rename, EL10) must be consulted,
	// and specifically the one this image will actually boot — see kdeDMUnit.
	// Checking only sddm broke both ways: an overlay that configured
	// plasmalogin read as "no autologin", so the skip that protects the
	// overlay's richer config didn't fire and writeSDDM clobbered it; and
	// stale sddm config on a plasmalogin image read as "already done", so
	// the DM that actually runs never got configured at all.
	sddm := func() bool {
		on := kvWithValue("User")
		dirs := []string{"etc/sddm.conf.d", "etc/plasmalogin.conf.d"}
		if kdeDMUnit(root) == "plasmalogin.service" {
			// PlasmaLogin is what boots; sddm.conf.d is inert here and must
			// not be read as evidence that autologin is configured.
			dirs = []string{"etc/plasmalogin.conf.d"}
		}
		for _, dir := range dirs {
			for _, name := range dirChildren(root, dir) {
				if hasActiveLine(readIfFile(root, store, dir+"/"+name), on) {
					return true
				}
			}
		}
		if kdeDMUnit(root) == "plasmalogin.service" {
			return hasActiveLine(readIfFile(root, store, "etc/plasmalogin.conf"), on)
		}
		return hasActiveLine(readIfFile(root, store, "etc/sddm.conf"), on)
	}
	greetd := func() bool {
		// [initial_session] is greetd's autologin table (vs a bare greeter).
		on := func(l string) bool { return strings.TrimSpace(l) == "[initial_session]" }
		return hasActiveLine(readIfFile(root, store, "etc/greetd/config.toml"), on)
	}
	lightdm := func() bool {
		on := kvWithValue("autologin-user")
		for _, name := range dirChildren(root, "etc/lightdm/lightdm.conf.d") {
			if hasActiveLine(readIfFile(root, store, "etc/lightdm/lightdm.conf.d/"+name), on) {
				return true
			}
		}
		return false
	}
	switch desktop {
	case "gnome":
		return gdm()
	case "kde":
		return sddm()
	case "niri", "cosmic":
		return greetd()
	case "xfce":
		return gdm() || lightdm() || greetd()
	}
	return false
}

func readIfFile(root *oci.Node, store oci.BlobStore, p string) string {
	n := root.File(p)
	if n == nil {
		return ""
	}
	c, err := readFile(store, n)
	if err != nil {
		return ""
	}
	return c
}

func dirChildren(root *oci.Node, p string) []string {
	d := root.Lookup(p)
	if d == nil || d.Type != oci.TypeDir {
		return nil
	}
	names := make([]string, 0, len(d.Children))
	for name := range d.Children {
		names = append(names, name)
	}
	return names
}

// hasActiveLine reports whether any non-blank, non-comment line satisfies on.
func hasActiveLine(content string, on func(string) bool) bool {
	for _, ln := range strings.Split(content, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") {
			continue
		}
		if on(t) {
			return true
		}
	}
	return false
}

// kvWithValue matches an active "key=value" line with a non-empty value —
// distinguishing configured autologin from a commented/empty default stanza.
func kvWithValue(key string) func(string) bool {
	return func(line string) bool {
		line = strings.ReplaceAll(line, " ", "")
		return strings.HasPrefix(line, key+"=") && len(line) > len(key)+1
	}
}
