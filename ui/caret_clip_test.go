package ui

import (
	"testing"

	"github.com/tyler-builds/jamb/internal/scene"
)

// caretQuad returns the caret's quad in the scene of the last frame, in device
// pixels, and the clip it is drawn in: the intersection of the clips around it.
func caretQuad(rt *Runtime) (q, clip scene.Rect, found bool) {
	want := rt.px(rt.textInput)
	var stack []scene.Rect
	cur := scene.Rect{X: -1e9, Y: -1e9, W: 2e9, H: 2e9}
	for _, op := range rt.scene.Ops {
		switch op.Kind {
		case scene.OpPushClip:
			stack = append(stack, cur)
			cur = cur.Intersect(op.Clip)
		case scene.OpPopClip:
			cur = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		case scene.OpQuads:
			for i := op.Start; i < op.End; i++ {
				if rt.scene.Quads[i].Bounds == want {
					q, clip, found = rt.scene.Quads[i].Bounds, cur, true
				}
			}
		}
	}
	return q, clip, found
}

// The caret at the start of a line of a text area is drawn whole, inside the
// clip of the area, which scrolls: in an empty borderless area, as a chat
// composer has, and at the start of a wrapped line, wherever the area's edge
// falls between device pixels, at scales of Windows displays. Centered on the
// line's start, half of it lay outside the clip, and at some fractions of a
// pixel none of it was left.
func TestCaretInsideTextAreaClip(t *testing.T) {
	long := "The quick brown fox jumps over the lazy dog and keeps running far away"
	for _, c := range []struct {
		name     string
		text     string
		wrapped  bool
		composer bool
	}{
		{"an empty composer", "", false, true},
		{"the start of a wrapped line", long, true, false},
	} {
		for _, s := range []float32{1, 1.25, 1.5, 1.75, 2, 3} {
			for k := range 20 {
				left := float32(k) / 20 // the area's left edge, between pixels
				v, h := NewSignal(c.text), NewFocusHandle()
				rt := NewRuntime(func(ctx *Context) Element {
					area := TextArea(v).Borderless().MaxHeight(Px(220)).Width(Full).FocusHandle(h).Label("Reply")
					if !c.composer {
						return Div().PaddingLeft(16 + left).PaddingTop(16).Width(Px(216)).Child(area)
					}
					// As Solo's composer: a padded, bordered box, with buttons beside the area.
					area = area.Placeholder("Reply to Solo…").MinRows(1).Marks(func(string) []TextMark { return nil })
					button := func() Element { return Div().Size(Px(28), Px(28)) }
					return Div().PaddingLeft(16 + left).PaddingTop(16).Width(Px(616)).Child(
						Div().Column().Justify(Center).PaddingLeft(8).PaddingRight(4).PaddingY(4).MinHeight(Px(44)).
							Radius(12).Border(1, ctx.Theme().BorderStrong).
							Child(Div().Row().Align(End).Gap(8).
								Child(Div().Column().Grow(1).MinWidth(Px(0)).PaddingY(4).Child(area)).
								Child(button()).Child(button())))
				}, DarkTheme(), nil)
				rt.SetViewport(800, 300, s)
				frame(rt)
				h.FocusNow()
				frame(rt)
				if c.wrapped {
					_, es, _ := rt.editorOf(rt.focusID)
					b, _ := es.layout.LineBounds(1)
					rt.hostTextSelect(b, b)
					frame(rt)
				}
				q, clip, ok := caretQuad(rt)
				if vis := q.Intersect(clip); !ok || vis.W < 1 || vis != q {
					t.Errorf("%s, scale %v, edge at +%v: the caret is %+v, its clip %+v; want it whole inside, a pixel wide at least",
						c.name, s, left, q, clip)
				}
			}
		}
	}
}
