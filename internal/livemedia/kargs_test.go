package livemedia

import (
	"strings"
	"testing"
)

func TestLiveKargsEscapesLabelSpaces(t *testing.T) {
	got := LiveKargs("snow", "Tuna OS", "snow.rootfs.sfs", "")
	if !strings.HasPrefix(got, `root=tbox:CDLABEL=Tuna\x20OS `) {
		t.Errorf("label space not escaped: %q", got)
	}
	n := 0
	for _, f := range strings.Fields(got) {
		if strings.HasPrefix(f, "root=") {
			n++
			if f != `root=tbox:CDLABEL=Tuna\x20OS` {
				t.Errorf("root argument = %q", f)
			}
		}
	}
	if n != 1 {
		t.Errorf("got %d root arguments, want 1: %q", n, got)
	}
}

func TestLiveKargsPlainLabel(t *testing.T) {
	want := "root=tbox:CDLABEL=TUNA tacklebox.live.squashimg=snow.rootfs.sfs" +
		" tacklebox.live.overlay.size=8192 enforcing=0" +
		" tacklebox.env=snow tacklebox.root=snow console=ttyS0,115200n8"
	got := LiveKargs("snow", "TUNA", "snow.rootfs.sfs", " tacklebox.root=snow")
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSelinuxKargs(t *testing.T) {
	base := LiveKargs("snow", "TUNA", "snow.rootfs.sfs", "")
	if !strings.Contains(base, " enforcing=0") {
		t.Fatalf("LiveKargs lacks enforcing=0: %q", base)
	}
	for _, c := range []struct {
		labelled, permissive, wantPermissive bool
	}{
		{true, false, false},
		{true, true, true},
		{false, false, true},
		{false, true, true},
	} {
		got := SelinuxKargs(base, c.labelled, c.permissive)
		if has := strings.Contains(got, "enforcing=0"); has != c.wantPermissive {
			t.Errorf("labelled=%t permissive=%t: enforcing=0 present=%t, want %t: %q",
				c.labelled, c.permissive, has, c.wantPermissive, got)
		}
	}
	got := SelinuxKargs(base, true, false)
	if strings.Contains(got, "  ") || !strings.Contains(got, "overlay.size=8192 tacklebox.env=snow") {
		t.Errorf("EnforcingKargs mangled the line: %q", got)
	}
}

func TestSelinuxKargsSelection(t *testing.T) {
	k := LiveKargs("e", "L", "e.sfs", "")
	if got := SelinuxKargs(k, true, false); strings.Contains(got, "enforcing=0") {
		t.Errorf("labelled root must drop enforcing=0: %s", got)
	}
	for _, c := range [][2]bool{{false, false}, {true, true}} {
		if got := SelinuxKargs(k, c[0], c[1]); got != k {
			t.Errorf("labelled=%v permissive=%v must keep enforcing=0: %s", c[0], c[1], got)
		}
	}
}
