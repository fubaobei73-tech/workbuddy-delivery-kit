// Package assets contains files embedded in the wbdk binary.
package assets

import _ "embed"

const (
	SkillName       = "wbdk-delivery"
	OwnershipMarker = "<!-- wbdk-owned-skill:v1 -->"
)

// SkillMD is installed to ~/.workbuddy/skills/wbdk-delivery/SKILL.md.
//
//go:embed skills/wbdk-delivery/SKILL.md
var SkillMD []byte
