package main

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

func TestDevVersion(t *testing.T) {
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "356be17a0c1d2e3f"}
	cases := []struct {
		settings []debug.BuildSetting
		want     string
	}{
		{nil, "dev"},
		{[]debug.BuildSetting{rev}, "dev+356be17"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "false"}}, "dev+356be17"},
		{[]debug.BuildSetting{rev, {Key: "vcs.modified", Value: "true"}}, "dev+356be17+dirty"},
		{[]debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}}, "dev+abc"},
	}
	for _, c := range cases {
		if got := devVersion("dev", c.settings); got != c.want {
			t.Errorf("devVersion(%v) = %q, want %q", c.settings, got, c.want)
		}
	}
}

func TestPSDToTreeCLIUsageAndFlags(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runPSDToTree([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit = %d, stderr = %s", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "figbridge psd-to-tree") {
		t.Fatalf("unexpected usage: %s", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runPSDToTree([]string{"--bogus-flag"}, &out, &errBuf); code != 2 {
		t.Fatalf("bad flag exit = %d, want 2", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := runPSDToTree(nil, &out, &errBuf); code != 2 {
		t.Fatalf("no args exit = %d, want 2", code)
	}
}

func TestPPTXToTreeCLIUsageAndFlags(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := runPPTXToTree([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit = %d, stderr = %s", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "figbridge pptx-to-tree") {
		t.Fatalf("unexpected usage: %s", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := runPPTXToTree([]string{"--bogus-flag"}, &out, &errBuf); code != 2 {
		t.Fatalf("bad flag exit = %d, want 2", code)
	}

	out.Reset()
	errBuf.Reset()
	if code := runPPTXToTree(nil, &out, &errBuf); code != 2 {
		t.Fatalf("no args exit = %d, want 2", code)
	}
}
