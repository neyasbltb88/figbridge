package main

import (
	"runtime/debug"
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
