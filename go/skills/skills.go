// Package skills embeds the agent skills that ship with the cms module. The
// admin's skills:install command writes them into an app's .agents/skills/
// through [github.com/DiVotek/tbtop-cms/go/cms.CMS.Skills].
package skills

import "embed"

// FS holds one folder per skill (tbtop-cms-go, tbtop-cms-content,
// tbtop-cms-analytics), each with its SKILL.md.
//
//go:embed all:tbtop-cms-go all:tbtop-cms-content all:tbtop-cms-analytics
var FS embed.FS
