package internal

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/neyasbltb88/figbridge/skills"
)

// Instructions go to the client in initialize: which skill to read before which work, for
// clients that do not load skills on their own.
const Instructions = `figbridge reads and edits the file open in Figma through the figbridge plugin.

A file the user gives is sorted before it is opened or passed to any tool:
- the user asks to lay out the file itself, or gives it with nothing else described → an HTML, PSD or PPTX file goes as is to html_to_tree / psd_to_tree / pptx_to_tree, never read, unpacked or rebuilt first: the converter renders it, packed pages and iframes included, and writes <file>.figma/ beside it; a picture is the reference of a measured layout;
- the user asks for a design of their own and the file is material for it (a logo, a photo, a source of copy) → import_image puts a picture in; no converter, no reference, no score_layout against it;
- otherwise ("something like this", "in this style") → ask the user which of the two it is.

Before the work, read the matching skill — as the MCP resource skill://<name>/SKILL.md or the prompt <name>, unless your client already loaded it:
- figma-layout — before laying out anything (a screen, a section, a card) from a picture, an HTML/PSD file or a description;
- figma-ui-design — before designing a screen or section from a description or on top of an existing design system;
- figma-components — before building anything that repeats or has states;
- figma-edit — before changing or syncing a screen that already exists, however small the change;
- figma-plugin-api — before the first use_figma call that changes the file;
- figma-read — before inspecting or analysing a design.`

const skillMIME = "text/markdown"

func skillURI(name, file string) string { return "skill://" + name + "/" + file }

// RegisterSkills serves every embedded skill as resources (skill://<name>/SKILL.md and
// skill://<name>/references/<file>) and as a prompt named after the skill.
func RegisterSkills(s *server.MCPServer) error {
	all, err := skills.All()
	if err != nil {
		return err
	}
	for _, sk := range all {
		for _, file := range sk.Files {
			uri := skillURI(sk.Name, file)
			desc := sk.Description
			if file != "SKILL.md" {
				desc = fmt.Sprintf("Reference of the %s skill", sk.Name)
			}
			name, f := sk.Name, file
			s.AddResource(
				mcp.NewResource(uri, sk.Name+"/"+file, mcp.WithResourceDescription(desc), mcp.WithMIMEType(skillMIME)),
				func(ctx context.Context, req mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
					text, err := skills.Read(name, f)
					if err != nil {
						return nil, err
					}
					return []mcp.ResourceContents{mcp.TextResourceContents{URI: uri, MIMEType: skillMIME, Text: text}}, nil
				},
			)
		}
		text := promptText(sk)
		desc := sk.Description
		s.AddPrompt(mcp.NewPrompt(sk.Name, mcp.WithPromptDescription(desc)),
			func(ctx context.Context, req mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
				return mcp.NewGetPromptResult(desc, []mcp.PromptMessage{
					mcp.NewPromptMessage(mcp.RoleUser, mcp.NewTextContent(text)),
				}), nil
			})
	}
	return nil
}

// promptText is the skill body; links to its references point at their resources.
func promptText(sk skills.Skill) string {
	text := sk.Body
	for _, file := range sk.Files[1:] {
		text = strings.ReplaceAll(text, "]("+file+")", "]("+skillURI(sk.Name, file)+")")
	}
	return text
}
