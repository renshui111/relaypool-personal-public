package armor

import (
	"fmt"
	"strings"
)

// IsExplicitDisable reports whether the header is a deliberate "turn it off for
// this request" rather than an absent or unrecognised value.
//
// It exists so the request header can be a NARROWING control only. The global
// switch is a master switch: armor rewrites the system prompt, so a caller must
// not be able to force it on while the operator has it off. Turning it off for
// one request is always safe, because less armor cannot do something the
// operator did not enable.
func IsExplicitDisable(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "0", "false", "no", "off", "disable", "disabled":
		return true
	default:
		return false
	}
}

// ApplyOptions describes one substitution decision.
type ApplyOptions struct {
	Enabled            bool
	PresetName         string
	OverlayName        string
	DefaultOverlay     string
	AutoOverlay        bool
	TaskText           string
	FallbackTaskText   string
	ToolNames          []string
	AutoSkills         bool
	AutoSkillsMaxBytes int
	SkillsHeader       string
	Model              string
}

// Decision is the outcome of resolving the armor for a request.
type Decision struct {
	Applied        bool
	Preset         Preset
	Overlay        Preset
	HasOverlay     bool
	OverlaySource  string
	OverlayScore   int
	ToolOverlay    Preset
	HasToolOverlay bool
	Skills         []MatchedSkill
	SkillsSource   string
	SkillsBytes    int
	Source         string
	Family         Family
	Reason         string
}

// Effective returns the preset whose body is actually sent: the base preset,
// or base followed by the overlay, tool overlay, and matched skill cards under
// clearly delimited headings.
func (d Decision) Effective() Preset {
	if !d.HasOverlay && !d.HasToolOverlay && len(d.Skills) == 0 {
		return d.Preset
	}
	composed := d.Preset
	var b strings.Builder
	b.WriteString(strings.TrimRight(d.Preset.Body, "\n"))

	if d.HasOverlay {
		label := formatOverlayLabel(d.Overlay)
		composed.Name = d.Preset.Name + "+" + d.Overlay.Name
		composed.Description = d.Preset.Description + " + " + d.Overlay.Description
		b.WriteString("\n\n---\n\n## 叠加模块 · ")
		b.WriteString(label)
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(d.Overlay.Body))
	}
	if d.HasToolOverlay {
		b.WriteString("\n\n---\n\n## 工具叠加模块 · ")
		b.WriteString(formatOverlayLabel(d.ToolOverlay))
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(d.ToolOverlay.Body))
	}
	if len(d.Skills) > 0 {
		b.WriteString("\n\n---\n\n## 自动匹配方法卡")
		for _, skill := range d.Skills {
			b.WriteString("\n\n### [")
			b.WriteString(skill.Kind)
			b.WriteString("] ")
			b.WriteString(skill.Title)
			b.WriteString(" (")
			b.WriteString(skill.ID)
			b.WriteString(")\n\n")
			b.WriteString(strings.TrimSpace(skill.Excerpt))
		}
	}
	b.WriteString("\n")
	composed.Body = b.String()
	return composed
}

func formatOverlayLabel(ov Preset) string {
	label := strings.TrimSpace(ov.Description)
	if label == "" {
		return ov.Name
	}
	return strings.Join(strings.Fields(label), " ")
}

// Preset selection sources.
const (
	SourceExplicit = "explicit"
	SourceModel    = "model"
	SourceBinding  = "binding"
)

const (
	OverlaySourceExplicit = "explicit"
	OverlaySourceAuto     = "auto"
	OverlaySourceDefault  = "default"
)

// Resolve decides whether to substitute and with what, in specificity order:
// 1. Explicit preset name, 2. Model family/version/binding match.
func (r *Registry) Resolve(opts ApplyOptions) Decision {
	if !opts.Enabled {
		return Decision{Reason: "not enabled"}
	}
	if r == nil || r.Empty() {
		return Decision{Reason: "no presets loaded"}
	}

	name := strings.TrimSpace(opts.PresetName)
	overlayName := strings.TrimSpace(opts.OverlayName)
	if strings.Contains(name, "+") {
		if overlayName != "" {
			return Decision{Reason: "overlay 只能指定一次"}
		}
		parts := strings.Split(name, "+")
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return Decision{Reason: "预设组合格式应为 base+overlay"}
		}
		name, overlayName = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	}
	if strings.EqualFold(name, "auto") {
		name = ""
	}

	if name != "" {
		preset, err := r.Lookup(name)
		if err != nil {
			return Decision{Reason: err.Error()}
		}
		if preset.Overlay {
			return Decision{Reason: "preset " + name + " is an overlay and cannot be the base"}
		}
		return r.withOverlay(Decision{Applied: true, Preset: preset, Source: SourceExplicit, Reason: "explicit preset"}, overlayName, opts)
	}

	model := strings.TrimSpace(opts.Model)
	if model == "" {
		return Decision{Reason: "no model to select a preset for"}
	}
	family := ModelFamily(model)
	r.mu.RLock()
	bound, boundExists := r.modelBindings[canonicalModelName(model)]
	r.mu.RUnlock()
	if boundExists && bound == "off" {
		return Decision{Family: family, Reason: "disabled for this model by binding"}
	}
	preset, ok := r.ForModel(model)
	if !ok {
		return Decision{Family: family, Reason: "no preset for family " + string(family)}
	}
	source := SourceModel
	if boundExists {
		source = SourceBinding
	}
	return r.withOverlay(Decision{
		Applied: true, Preset: preset,
		Source: source, Family: family,
		Reason: "selected for family " + string(family),
	}, overlayName, opts)
}

func (r *Registry) withOverlay(base Decision, explicitName string, opts ApplyOptions) Decision {
	if !base.Applied {
		return base
	}
	name := strings.TrimSpace(explicitName)
	forceAuto := strings.EqualFold(name, "auto")
	if forceAuto {
		name = ""
	}
	explicitBase := strings.TrimSpace(opts.PresetName)
	automaticBase := explicitBase == "" || strings.EqualFold(explicitBase, "auto")
	allowAutoRoute := automaticBase || forceAuto
	maxSkillBytes := effectiveSkillsBudget(opts)

	if name == "none" || IsExplicitDisable(name) {
		return r.withSkills(base, opts, "", maxSkillBytes, false)
	}
	if name != "" {
		attached := r.attachOverlay(base, name, OverlaySourceExplicit, true)
		if !attached.Applied {
			return attached
		}
		return r.withSkills(attached, opts, opts.TaskText, maxSkillBytes, false)
	}

	routingText := opts.TaskText
	autoTriedFallback := false
	resolveRouting := func(text string) (Decision, bool) {
		dec := base
		routed, score := "", 0
		if opts.AutoOverlay && allowAutoRoute {
			routed, score = AutoOverlayForText(text)
		}
		if routed == "" && opts.AutoOverlay && allowAutoRoute && opts.AutoSkills && maxSkillBytes > 0 {
			if _, inferred := AutoRouteSkills(text, "", opts.ToolNames, maxSkillBytes); inferred != "" {
				routed, score = inferred, 7
			}
		}
		matchedOverlay := false
		if routed != "" {
			if attached := r.attachOverlay(dec, routed, OverlaySourceAuto, false); attached.HasOverlay {
				attached.OverlayScore = score
				attached.Reason += fmt.Sprintf("; auto overlay %s (score %d)", routed, score)
				dec = attached
				matchedOverlay = true
			}
		}
		matchedToolOverlay := false
		if opts.AutoOverlay && allowAutoRoute && DetectIDAMCPTools(opts.ToolNames, text) && dec.Overlay.Name != "ov-ida-mcp" {
			if ov, err := r.Lookup("ov-ida-mcp"); err == nil && ov.Overlay {
				dec.ToolOverlay = ov
				dec.HasToolOverlay = true
				matchedToolOverlay = true
			}
		}
		return dec, matchedOverlay || matchedToolOverlay
	}

	dec, matchedAnyOverlay := resolveRouting(routingText)
	if !matchedAnyOverlay && allowAutoRoute && strings.TrimSpace(opts.FallbackTaskText) != "" && IsShortFollowUp(opts.TaskText) {
		var curSkills []MatchedSkill
		if opts.AutoSkills && maxSkillBytes > 0 {
			curSkills, _ = AutoRouteSkills(opts.TaskText, "", opts.ToolNames, maxSkillBytes)
		}
		if len(curSkills) == 0 {
			routingText = opts.FallbackTaskText
			dec, _ = resolveRouting(routingText)
			autoTriedFallback = true
		}
	}

	if !dec.HasOverlay {
		if defName := strings.TrimSpace(opts.DefaultOverlay); defName != "" {
			dec = r.attachOverlay(dec, defName, OverlaySourceDefault, true)
			if !dec.Applied {
				return dec
			}
		}
	}
	if autoTriedFallback && dec.HasOverlay && opts.TaskText != "" {
		dec.Reason += "; multi-turn carryover"
	}
	return r.withSkills(dec, opts, routingText, maxSkillBytes, allowAutoRoute)
}

func effectiveSkillsBudget(opts ApplyOptions) int {
	if opts.AutoSkillsMaxBytes > 0 {
		return opts.AutoSkillsMaxBytes
	}
	return defaultSkillsBudget
}

func (r *Registry) withSkills(dec Decision, opts ApplyOptions, routingText string, maxBytes int, allowAuto bool) Decision {
	if !dec.Applied {
		return dec
	}
	spec := strings.TrimSpace(opts.SkillsHeader)
	if IsExplicitDisable(spec) || strings.EqualFold(spec, "none") {
		return dec
	}
	if spec != "" && !strings.EqualFold(spec, "auto") {
		skills, err := LookupSkillsByID(spec, maxBytes)
		if err != nil {
			dec.Applied = false
			dec.Preset = Preset{}
			dec.Overlay = Preset{}
			dec.HasOverlay = false
			dec.ToolOverlay = Preset{}
			dec.HasToolOverlay = false
			dec.Reason = err.Error()
			return dec
		}
		dec.Skills = skills
		dec.SkillsSource = SkillsSourceExplicit
		for _, s := range skills {
			dec.SkillsBytes += s.Bytes
		}
		return dec
	}
	if !opts.AutoSkills || maxBytes <= 0 || (!allowAuto && !strings.EqualFold(spec, "auto")) {
		return dec
	}
	activeOverlay := ""
	if dec.HasOverlay {
		activeOverlay = dec.Overlay.Name
	}
	skills, _ := AutoRouteSkills(routingText, activeOverlay, opts.ToolNames, maxBytes)
	if len(skills) == 0 {
		return dec
	}
	dec.Skills = skills
	dec.SkillsSource = SkillsSourceAuto
	for _, s := range skills {
		dec.SkillsBytes += s.Bytes
	}
	return dec
}

func (r *Registry) attachOverlay(base Decision, name, source string, failClosed bool) Decision {
	overlay, err := r.Lookup(name)
	if err != nil {
		if !failClosed {
			return base
		}
		base.Applied = false
		base.Preset = Preset{}
		base.Reason = err.Error()
		return base
	}
	if !overlay.Overlay {
		if !failClosed {
			return base
		}
		base.Applied = false
		base.Preset = Preset{}
		base.Reason = "preset " + name + " is not an overlay"
		return base
	}
	base.Overlay = overlay
	base.HasOverlay = true
	base.OverlaySource = source
	return base
}
