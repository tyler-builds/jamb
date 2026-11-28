package text

import (
	"os"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// A face the app registers for the UI family replaces the whole family: a
// weight the app gave no face for is drawn with the nearest one it gave, and
// the system's fonts are not looked up for it.
func TestRegisterReplacesFamily(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(FamilySans, Regular, goregular.TTF); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(FamilySans, Bold, gobold.TTF); err != nil {
		t.Fatal(err)
	}
	want := map[Weight]*Font{
		Light:    r.families[FamilySans].sources[faceKey{Regular, false}].font,
		Regular:  r.families[FamilySans].sources[faceKey{Regular, false}].font,
		Medium:   r.families[FamilySans].sources[faceKey{Regular, false}].font, // the nearest
		Semibold: r.families[FamilySans].sources[faceKey{Bold, false}].font,
		Bold:     r.families[FamilySans].sources[faceKey{Bold, false}].font,
	}
	for w, f := range want {
		if got := r.Font(FamilySans, w, false); got != f {
			t.Errorf("weight %d resolved to %q, want the app's face %q", w, got.Name, f.Name)
		}
		if got := r.Font(FamilySans, w, true); got != f {
			t.Errorf("italic weight %d resolved to %q, want the app's upright face %q", w, got.Name, f.Name)
		}
	}
	if r.system {
		t.Error("the system's fonts were looked up for a family the app replaced")
	}
	// Another family still has the system's faces.
	if f := r.Font(FamilyMono, Regular, false); f == nil || !r.system {
		t.Errorf("the mono family resolved to %v without the system's fonts", f)
	}
	if got := r.Font(FamilySans, Regular, false); got != want[Regular] {
		t.Errorf("after the system's fonts were added, Regular resolved to %q, want the app's face", got.Name)
	}
}

// A face registered after the system's fonts were added replaces the family too.
func TestRegisterAfterSystem(t *testing.T) {
	r := NewRegistry()
	r.Font(FamilySans, Regular, false)
	if err := r.Register(FamilySans, Regular, goregular.TTF); err != nil {
		t.Fatal(err)
	}
	app := r.families[FamilySans].sources[faceKey{Regular, false}].font
	if got := r.Font(FamilySans, Bold, false); got != app {
		t.Errorf("Bold resolved to %q, want the app's Regular face", got.Name)
	}
}

// The weights of a variable font share one parse of the file.
func TestVariableWeightsShareParse(t *testing.T) {
	if _, err := os.Stat(variableFont); err != nil {
		t.Skip("no variable font:", err)
	}
	pf := parsedFiles{}
	base, err := pf.load(fontFile{path: variableFont})
	if err != nil {
		t.Fatal(err)
	}
	bold, err := pf.load(fontFile{path: variableFont, wght: Bold})
	if err != nil {
		t.Fatal(err)
	}
	if bold == base || !bold.varied {
		t.Fatal("the Bold instance is not a face of its own")
	}
	if bold.sf != base.sf {
		t.Error("the Bold instance parsed the file again")
	}
	// The shaper keeps a shaping font per *font.Font: each weight has its own.
	if bold.face.Font == base.face.Font {
		t.Error("the Bold instance shares the default instance's *font.Font")
	}
	if fontOf(bold.face) != bold || fontOf(base.face) != base {
		t.Error("a shaping face does not map back to its font")
	}
	if len(pf) != 1 {
		t.Errorf("%d files parsed, want 1", len(pf))
	}
}
