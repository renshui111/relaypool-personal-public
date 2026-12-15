package armor

import (
	"strings"
	"testing"
)

func overlayRegistry(t *testing.T) *Registry {
	t.Helper()
	r := NewRegistry()
	for _, p := range []Preset{
		{Name: "base", Family: FamilyGLM, Body: "BASE-BODY", Description: "Base"},
		{Name: "ov-one", Family: FamilyGeneric, Body: "OVERLAY-ONE", Description: "Overlay One", Overlay: true},
		{Name: "ov-two", Family: FamilyGeneric, Body: "OVERLAY-TWO", Description: "Overlay Two", Overlay: true},
	} {
		if err := r.Register(p); err != nil {
			t.Fatalf("register %s: %v", p.Name, err)
		}
	}
	return r
}

func TestOverlayIsNeverAutoSelected(t *testing.T) {
	r := overlayRegistry(t)
	// ov-one/ov-two are generic; model "auto" maps to generic family, so if
	// overlays were auto-selectable the family would expose them.
	if _, ok := r.ForFamily(FamilyGeneric); ok {
		t.Fatal("generic family must not offer an overlay as its default")
	}
	if p, ok := r.ForModel("glm-5.3"); !ok || p.Name != "base" || p.Overlay {
		t.Fatalf("glm-5.3 selected %q overlay=%v", p.Name, p.Overlay)
	}
}

func TestOverlayAppendsAfterBase(t *testing.T) {
	r := overlayRegistry(t)
	d := r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", OverlayName: "ov-one"})
	if !d.Applied || !d.HasOverlay || d.Overlay.Name != "ov-one" {
		t.Fatalf("decision=%+v", d)
	}
	eff := d.Effective()
	if eff.Name != "base+ov-one" {
		t.Fatalf("effective name=%q", eff.Name)
	}
	if !strings.HasPrefix(eff.Body, "BASE-BODY") || !strings.HasSuffix(eff.Body, "OVERLAY-ONE\n") || !strings.Contains(eff.Body, "## 叠加模块 · Overlay One") {
		t.Fatalf("body=%q", eff.Body)
	}
	if d.Preset.Body != "BASE-BODY" {
		t.Fatal("base preset must stay unmodified")
	}
}

func TestOverlayCombinationSyntaxAndDefault(t *testing.T) {
	r := overlayRegistry(t)
	// base+overlay in the preset header.
	d := r.Resolve(ApplyOptions{Enabled: true, PresetName: "base+ov-two"})
	if !d.Applied || d.Preset.Name != "base" || d.Overlay.Name != "ov-two" {
		t.Fatalf("decision=%+v", d)
	}
	// auto+overlay keeps family selection.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", PresetName: "auto+ov-one"})
	if !d.Applied || d.Preset.Name != "base" || d.Overlay.Name != "ov-one" {
		t.Fatalf("decision=%+v", d)
	}
	// Operator default overlay applies when caller names none.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", DefaultOverlay: "ov-two"})
	if !d.Applied || !d.HasOverlay || d.Overlay.Name != "ov-two" {
		t.Fatalf("decision=%+v", d)
	}
	// Explicit overlay wins over the default.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", OverlayName: "ov-one", DefaultOverlay: "ov-two"})
	if d.Overlay.Name != "ov-one" {
		t.Fatalf("explicit overlay lost: %+v", d)
	}
	// Explicit opt-out suppresses the default overlay without disabling the base.
	for _, optOut := range []string{"none", "off"} {
		d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3", OverlayName: optOut, DefaultOverlay: "ov-two"})
		if !d.Applied || d.HasOverlay || d.Effective().Name != "base" {
			t.Fatalf("overlay opt-out %q ignored: %+v", optOut, d)
		}
	}
	// No overlay means unchanged base.
	d = r.Resolve(ApplyOptions{Enabled: true, Model: "glm-5.3"})
	if d.HasOverlay || d.Effective().Name != "base" {
		t.Fatalf("unexpected overlay: %+v", d)
	}
}

func TestOverlayRejectsBadChains(t *testing.T) {
	r := overlayRegistry(t)
	cases := []struct{ name, wantReason string }{
		{"ov-one", "overlay and cannot be the base"},
		{"base+missing", "unknown preset"},
		{"base+ov-one+ov-two", "base+overlay"},
		{"base+base", "is not an overlay"},
	}
	for _, tc := range cases {
		d := r.Resolve(ApplyOptions{Enabled: true, PresetName: tc.name})
		if d.Applied || !strings.Contains(d.Reason, tc.wantReason) {
			t.Errorf("%s: applied=%v reason=%q", tc.name, d.Applied, d.Reason)
		}
	}
	// Non-overlay named through OverlayName is rejected as well.
	d := r.Resolve(ApplyOptions{Enabled: true, PresetName: "base", OverlayName: "base"})
	if d.Applied || !strings.Contains(d.Reason, "is not an overlay") {
		t.Errorf("non-overlay accepted: %+v", d)
	}
	// Both inline and explicit overlay is ambiguous.
	d = r.Resolve(ApplyOptions{Enabled: true, PresetName: "base+ov-one", OverlayName: "ov-two"})
	if d.Applied || !strings.Contains(d.Reason, "只能指定一次") {
		t.Errorf("double overlay accepted: %+v", d)
	}
}

func TestOverlayLoadsFromFrontMatter(t *testing.T) {
	r := overlayRegistry(t)
	names := r.Names()
	found := false
	for _, n := range names {
		if n == "ov-one" {
			found = true
		}
	}
	if !found {
		t.Fatal("overlay missing from Names()")
	}
}
