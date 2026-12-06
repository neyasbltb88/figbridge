package skills

import (
	"strings"
	"testing"
)

func TestAllSkillsLoad(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"figma-components", "figma-layout", "figma-plugin-api", "figma-read", "figma-ui-design"}
	if len(all) != len(want) {
		t.Fatalf("got %d skills, want %d", len(all), len(want))
	}
	for i, s := range all {
		if s.Name != want[i] {
			t.Fatalf("skill %d is %q, want %q", i, s.Name, want[i])
		}
		if s.Files[0] != "SKILL.md" || strings.HasPrefix(s.Body, "---") || !strings.HasPrefix(s.Body, "# ") {
			t.Fatalf("%s: files %v, body starts %q", s.Name, s.Files, s.Body[:10])
		}
	}
	api := all[2]
	if len(api.Files) != 2 || api.Files[1] != "references/fig-builder.md" {
		t.Fatalf("figma-plugin-api files: %v", api.Files)
	}
	ui := all[4]
	if len(ui.Files) != 2 || ui.Files[1] != "references/critique-checklist.md" {
		t.Fatalf("figma-ui-design files: %v", ui.Files)
	}
}

func TestFrontmatter(t *testing.T) {
	meta, body, err := frontmatter("---\nname: x\ndescription: Does y: and z.\n---\n\n# X\n")
	if err != nil || meta["name"] != "x" || meta["description"] != "Does y: and z." || body != "# X\n" {
		t.Fatalf("%v %q %v", meta, body, err)
	}
	if _, _, err := frontmatter("# no meta"); err == nil {
		t.Fatal("expected an error")
	}
}
