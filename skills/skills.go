// Package skills embeds the skills of this directory (<name>/SKILL.md and <name>/references/*)
// so the server can hand them to any MCP client as resources and prompts.
package skills

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed figma-*
var files embed.FS

// Skill is one skill directory.
type Skill struct {
	Name        string
	Description string
	// Body is SKILL.md without its frontmatter.
	Body string
	// Files are the skill's files relative to its directory, SKILL.md first.
	Files []string
}

// All returns the embedded skills sorted by name.
func All() ([]Skill, error) {
	dirs, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		s, err := load(d.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Read returns a file of a skill, e.g. Read("figma-plugin-api", "references/fig-builder.md").
func Read(name, file string) (string, error) {
	b, err := files.ReadFile(name + "/" + file)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), nil
}

func load(dir string) (Skill, error) {
	text, err := Read(dir, "SKILL.md")
	if err != nil {
		return Skill{}, err
	}
	meta, body, err := frontmatter(text)
	if err != nil {
		return Skill{}, fmt.Errorf("%s/SKILL.md: %w", dir, err)
	}
	if meta["name"] != dir {
		return Skill{}, fmt.Errorf("%s/SKILL.md: name %q must match the directory", dir, meta["name"])
	}
	if meta["description"] == "" {
		return Skill{}, fmt.Errorf("%s/SKILL.md: description is empty", dir)
	}
	s := Skill{Name: dir, Description: meta["description"], Body: body, Files: []string{"SKILL.md"}}
	err = fs.WalkDir(files, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if rel := strings.TrimPrefix(p, dir+"/"); rel != "SKILL.md" {
			s.Files = append(s.Files, rel)
		}
		return nil
	})
	return s, err
}

// frontmatter splits "---\nkey: value\n---\nbody" into its keys and the body.
func frontmatter(text string) (map[string]string, string, error) {
	if !strings.HasPrefix(text, "---\n") {
		return nil, "", fmt.Errorf("no frontmatter")
	}
	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		return nil, "", fmt.Errorf("frontmatter is not closed")
	}
	meta := map[string]string{}
	for _, line := range strings.Split(text[4:4+end], "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			meta[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return meta, strings.TrimLeft(text[4+end+5:], "\n"), nil
}
