package ui

import (
	"image"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tyler-builds/jamb/access"
	"github.com/tyler-builds/jamb/input"
	"github.com/tyler-builds/jamb/internal/scene"
	"github.com/tyler-builds/jamb/internal/text"
)

// The editor is the text-editing core behind TextInput and TextArea: one
// node that measures and paints its own text, selection and caret, and
// handles keyboard, mouse, clipboard and undo itself.

const (
	caretBlinkStop = 15 * time.Second // after this long without activity the caret stays solid
	undoGroupTime  = time.Second
	maxUndo        = 500
)

type editKind uint8

const (
	editOther editKind = iota
	editTyping
	editDeleting
)

type editSnap struct {
	value         string
	caret, anchor int
}

// editState is the persistent state of one editor (kept in nodeState).
type editState struct {
	caret, anchor int // byte offsets; the selection is between them
	prefX         float32
	havePrefX     bool

	undo, redo []editSnap
	lastKind   editKind
	lastEdit   time.Time
	known      string // value as last seen, to notice outside changes
	knownSet   bool

	scrollX  float32 // single-line horizontal scroll
	activity time.Time
	dragging bool
	// wordA and wordB are the word a finger's long press selected, while its
	// drag selects by words from it (see wordDrag); equal otherwise.
	wordA     int
	wordB     int
	clicks    int
	lastClick time.Time
	lastX     float32
	lastY     float32
	reveal    bool

	// The access content of the text, and the layout it was made from (see textContent).
	content       *access.TextContent
	contentLayout *text.Layout

	// comp is what an input method is composing here (see composition).
	comp composition

	// runs are the pieces of the last layout, for a window that lays the text
	// out itself (see textRuns).
	runs fieldRuns

	// The marks of the value marksV, for a field with marks (see marksOf), and
	// the syntax hidden when it was last laid out (see marksChanged).
	marks    []TextMark
	marksV   string
	marksSet bool
	hid      [][2]int
	present  presentCache

	// From the last paint, for hit testing. While a composition shows, the
	// layout is of the text with the composition in it. drawn is what the
	// layout shows of the value, and how offsets map between them.
	layout           *text.Layout
	drawn            presented
	originX, originY float32 // text origin relative to the node
}

func (es *editState) selection() (int, int) {
	return min(es.caret, es.anchor), max(es.caret, es.anchor)
}

func (es *editState) hasSelection() bool { return es.caret != es.anchor }

// sync notices value changes that did not come from this editor (the app
// set the signal): they reset undo history and clamp the caret.
func (es *editState) sync(v string) {
	if es.knownSet && es.known == v {
		return
	}
	if es.knownSet {
		es.undo, es.redo = nil, nil
		es.lastKind = editOther
	}
	es.known, es.knownSet = v, true
	es.caret = clampToRune(v, es.caret)
	es.anchor = clampToRune(v, es.anchor)
}

func clampToRune(s string, i int) int {
	i = min(max(i, 0), len(s))
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// editorElement is the internal element TextInput and TextArea expand into.
type editorElement struct {
	value       *Signal[string]
	placeholder string
	name        string // the accessible name, see TextInputElement.Label
	labelledBy  []string
	describedBy []string
	multiline   bool
	align       Alignment // where a single-line editor's text sits in its box (see alignOffset)
	onSubmit    func(string)
	onChange    func(string)
	onKeyDown   func(*KeyEvent) // see TextInputElement.OnKeyDown; runs before the editor's keys
	onBlur      func()
	onCancel    func()
	// onPasteImage takes an image pasted when the clipboard has no text.
	onPasteImage func(image.Image)
	description  string // a literal description, read after the name (see fieldOptions)
	onStep       func(dir int)
	style        Style
	autoFocus    bool
	handle       *FocusHandle
	part         string // the Text part of the field, see asPart
	selection    Color  // the background of the selected text (FieldStyle.Selection)
	// selectionText is the color of the selected text, drawn over the selection;
	// unset, the selected text keeps its color.
	selectionText Color
	// placeholderColor is the color of the placeholder; unset, it is the text color.
	placeholderColor Color
	// invalid and required are the states a Field gives the field (see fieldWire).
	invalid, required bool
	// readOnly shows the text and lets it be selected and copied, but not
	// changed. disabled also takes the field out of the tab order and ignores
	// the pointer.
	readOnly, disabled bool
	// password is set on a masked field (see TextInputElement.Masked): copy and
	// cut do nothing, a word is the whole text, an input method's composition is
	// not shown, and assistive technology reads it as a password field. Unless
	// revealed is set too, the text is drawn, and read, as a bullet for each
	// character (see hidden).
	password, revealed bool
	// clearable is set on a field that Escape clears (see TextInputElement.Clearable).
	clearable bool
	// format is the shape the field shows its text in, and accept decides whether an
	// edit by the user may change the text (see TextInputElement.Format and Accept).
	format *InputFormat
	accept func(string) bool
	// marks styles the text as it is edited (see TextAreaElement.Marks).
	marks func(string) []TextMark
	// purpose is what the field holds, for input methods (see TextPurpose), and
	// autofill what a browser may fill it with (see TextInputElement.Autofill).
	purpose  TextPurpose
	autofill Autofill
}

// hidden reports whether the editor draws its text as bullets (see present).
func (e *editorElement) hidden() bool { return e.password && !e.revealed }

// maskBullet is what a masked field draws for each character of its text, as a
// Windows password box does.
const maskBullet = "•"

// present returns what the editor shows for its text v, and how offsets map between
// them. A masked field shows a bullet for each character (grapheme cluster), so
// that the caret and the selection move by the characters of v, and shows no
// literals of its format. A field with a format shows v in its shape (see
// InputFormat.present). Any other field shows v as it is.
func (rt *Runtime) present(e *editorElement, v string) presented {
	switch {
	case e.hidden():
		stops := rt.text.GraphemeStops(v)
		at := make([]int, len(stops))
		for i := range at {
			at[i] = i * len(maskBullet)
		}
		return presented{shown: strings.Repeat(maskBullet, len(stops)-1), raw: stops, at: at}
	case e.format != nil:
		return e.format.present(v)
	}
	return presented{shown: v}
}

// prompt returns what the editor draws after its text v for the slots of its
// template not filled yet, in the placeholder's color (see InputFormat.prompt), or
// "". It is drawn only: it is not in the value, the layout or what assistive
// technology reads. An empty field shows it while it has focus, and while it has
// not, its placeholder when it has one. A masked field shows none.
func (e *editorElement) prompt(v string, focused bool) string {
	if e.format == nil || e.hidden() || (v == "" && !focused && e.placeholder != "") {
		return ""
	}
	return e.format.prompt(v)
}

// locked reports whether the text can't be changed by the user or by
// assistive technology.
func (e *editorElement) locked() bool { return e.readOnly || e.disabled }

func (*editorElement) isElement() {}

func (e *editorElement) textStyle(n *node) text.Style {
	st := n.textStyle()
	st.NoWrap = !e.multiline
	return st
}

// fieldMinChars is the text whose width is the automatic minimum of a text field
// in a shrinking row (its min-content width): about six digits, as a short value
// needs. The minimum grows with the text size, and MinWidth replaces it.
const fieldMinChars = "000000"

// measureEditor sizes the editor to its content: one line at least.
func (n *node) measureEditor(maxWidth float32) (float32, float32) {
	e := n.editor
	v := e.value.Peek()
	var spans []text.Span
	if v == "" {
		v = e.placeholder
	} else {
		pr := n.rt.presentDrawn(n, v)
		v, spans = pr.shown, pr.spans
	}
	// Lines wrap where paintEditor wraps them, a hair past the width, so that
	// the layout measured is the one painted: a long text is laid out once.
	w := maxWidth + 0.01
	if !e.multiline {
		w = float32(math.Inf(1))
	}
	lw, lh := n.rt.text.Size(v, e.textStyle(n), spans, w)
	return lw + 2, lh // room for the caret at the end
}

// buildEditor realizes an editor element. Its handlers live on a synthetic
// div so focus, key and pointer routing work exactly as for any element.
func (rt *Runtime) buildEditor(e *editorElement, n *node, inh textStyle) {
	n.editor = e
	s := Style{Cursor: CursorText}.Merge(e.style)
	n.style = s
	n.ts = inh.inherit(&s)
	n.lay.Style = s.layoutStyle(1)
	n.lay.Measure = n
	n.st = rt.state(n.id)
	if n.st.edit == nil {
		n.st.edit = &editState{}
	}
	n.st.edit.marksSet = false // the marks function may be new
	id := n.id
	if e.disabled {
		// A disabled field shows its text and nothing else: it can't be focused,
		// selected or edited.
		s.Cursor = CursorDefault
		n.style = s
		d := &DivElement{style: s}
		d.asPart(e.part)
		d.access().disabled = true
		d.access().labelledBy, d.access().describedBy = e.labelledBy, e.describedBy
		n.div = d
		rt.setOverhang(n)
		return
	}
	d := &DivElement{style: s, focusable: true, capture: true, selects: selectsText, autoFocus: e.autoFocus, handle: e.handle}
	d.asPart(e.part)
	if e.multiline {
		d.KeyContext("Editor mode=full")
	} else {
		d.KeyContext("Editor mode=single_line")
	}
	// The keys of a field are actions (see DefaultBindings).
	for _, ea := range editorActions {
		fn := ea.fn
		d.OnAction(ea.a, func() {
			rt.commitComposition()
			fn(rt, id)
		})
	}
	d.h.onMouseDown = func(ev *MouseEvent) { rt.editorMouseDown(id, ev) }
	d.contextMenu = func() []MenuItem { return rt.editorMenu(id) }
	d.h.onMouseMove = func(ev *MouseEvent) { rt.editorMouseMove(id, ev) }
	d.h.onMouseUp = func(*MouseEvent) {
		if n := rt.byID[id]; n != nil {
			n.st.edit.dragging = false
			n.st.edit.wordA, n.st.edit.wordB = 0, 0
		}
	}
	if e.onStep != nil {
		// A stepping field takes Up and Down from the keys of the field, so they
		// step its value rather than move the caret.
		d.OnAction(moveUp, func() { e.onStep(1) })
		d.OnAction(moveDown, func() { e.onStep(-1) })
	}
	d.h.onTextInput = func(s string) { rt.editorTyped(id, s) }
	d.h.onFocus = func() { rt.editorTouched(id) }
	d.h.onBlur = e.onBlur
	if e.marks != nil {
		// A field with marks hides its syntax without focus.
		blur := e.onBlur
		d.h.onBlur = func() {
			if n := rt.byID[id]; n != nil {
				rt.invalidateLayout(n)
			}
			if blur != nil {
				blur()
			}
		}
	}
	if e.format != nil {
		// Leaving the field puts its value in its shortest form first, so that the
		// field's own onBlur (a Field's check) sees it.
		blur := e.onBlur
		d.h.onBlur = func() {
			rt.editorNormalize(id)
			if blur != nil {
				blur()
			}
		}
	}
	if len(e.labelledBy) > 0 || len(e.describedBy) > 0 {
		d.access().labelledBy, d.access().describedBy = e.labelledBy, e.describedBy
	}
	if e.description != "" {
		d.access().description = e.description
	}
	d.access().invalid, d.access().required = e.invalid, e.required
	d.access().readOnly = e.readOnly
	n.div = d
	rt.setOverhang(n)
}

func (rt *Runtime) editorOf(id uint64) (*node, *editState, string) {
	n := rt.byID[id]
	if n == nil || n.editor == nil || n.st == nil || n.st.edit == nil {
		return nil, nil, ""
	}
	v := n.editor.value.Peek()
	n.st.edit.sync(v)
	return n, n.st.edit, v
}

// editorTouched restarts the caret blink and asks for the caret to be
// scrolled into view on the next paint.
func (rt *Runtime) editorTouched(id uint64) {
	if n := rt.byID[id]; n != nil && n.st != nil && n.st.edit != nil {
		n.st.edit.activity = rt.now()
		n.st.edit.reveal = true
		rt.marksChanged(n)
	}
	rt.needPaint = true
	rt.requestFrame()
}

func (rt *Runtime) now() time.Time {
	if rt.clock != nil {
		return rt.clock()
	}
	return time.Now()
}

// ---- edits ----

// editorSet replaces the value, recording undo history. Consecutive typing
// (or deleting) within a second forms one undo step; a typed space ends it. A
// field with Accept refuses a value it does not accept: nothing changes, not
// even the caret. The empty value is always accepted.
func (rt *Runtime) editorSet(id uint64, nv string, caret int, kind editKind) {
	n, _, v := rt.editorOf(id)
	if n == nil {
		return
	}
	if nv != v && nv != "" && n.editor.accept != nil && !n.editor.accept(nv) {
		return
	}
	rt.editorApply(id, nv, caret, kind)
}

// editorApply is editorSet without the field's Accept.
func (rt *Runtime) editorApply(id uint64, nv string, caret int, kind editKind) {
	n, es, v := rt.editorOf(id)
	if n == nil || (nv != v && n.editor.locked()) {
		return
	}
	if nv != v {
		now := rt.now()
		grouped := kind != editOther && kind == es.lastKind && now.Sub(es.lastEdit) < undoGroupTime
		if !grouped {
			es.undo = append(es.undo, editSnap{v, es.caret, es.anchor})
			if len(es.undo) > maxUndo {
				es.undo = es.undo[1:]
			}
		}
		es.redo = nil
		es.lastKind, es.lastEdit = kind, now
		es.known = nv
	}
	es.caret, es.anchor = caret, caret
	es.havePrefX = false
	if nv != v {
		n.editor.value.Set(nv)
		if n.editor.onChange != nil {
			n.editor.onChange(nv)
		}
	}
	rt.editorTouched(id)
}

func (rt *Runtime) editorInsert(id uint64, s string, kind editKind) {
	rt.editorInput(id, s, kind, false)
}

// editorInput types s in place of the selection, or pastes it (paste set). A field
// with a format changes its value as the format says (see InputFormat.edit), and
// an edit the format refuses changes nothing.
func (rt *Runtime) editorInput(id uint64, s string, kind editKind, paste bool) {
	n, es, v := rt.editorOf(id)
	if n == nil {
		return
	}
	if !n.editor.multiline {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	a, b := es.selection()
	if a != b {
		kind = editOther // replacing a selection is its own undo step
	}
	nv, caret := v[:a]+s+v[b:], a+len(s)
	if f := n.editor.format; f != nil {
		var ok bool
		if nv, caret, ok = f.edit(v, a, b, s, paste); !ok {
			return
		}
	}
	rt.editorSet(id, nv, caret, kind)
	if s == " " {
		es.lastKind = editOther // words are undo steps
	}
}

func (rt *Runtime) editorDelete(id uint64, from, to int) {
	rt.editorRemove(id, from, to, editDeleting)
}

// editorRemove deletes the bytes from to to of the value, as an edit of the kind.
// The characters after them move to the slots before in a field with a format
// (see InputFormat.del).
func (rt *Runtime) editorRemove(id uint64, from, to int, kind editKind) {
	n, _, v := rt.editorOf(id)
	from, to = min(from, to), max(from, to)
	if n == nil || from == to {
		return
	}
	nv, caret := v[:from]+v[to:], from
	if f := n.editor.format; f != nil {
		nv, caret = f.del(v, from, to)
	}
	rt.editorSet(id, nv, caret, kind)
}

// editorReplaceAll replaces the whole value with s, as assistive technology sets
// it. A field with a format takes s as pasted text, so "(555) 123-4567" gives a
// phone number its digits; a text that gives nothing the format takes changes
// nothing.
func (rt *Runtime) editorReplaceAll(id uint64, s string) {
	n, _, v := rt.editorOf(id)
	if n == nil {
		return
	}
	nv, caret := s, len(s)
	if f := n.editor.format; f != nil && s != "" {
		var ok bool
		if nv, caret, ok = f.edit(v, 0, len(v), s, true); !ok {
			return
		}
	}
	rt.editorSet(id, nv, caret, editOther)
}

// editorNormalize puts the value of a field with a format in its shortest form, as
// leaving the field does (see InputFormat.normalize), as an undo step of its own.
// The field's Accept is not asked.
func (rt *Runtime) editorNormalize(id uint64) {
	n, es, v := rt.editorOf(id)
	if n == nil || n.editor.format == nil || n.editor.locked() {
		return
	}
	if nv := n.editor.format.normalize(v); nv != v {
		rt.editorApply(id, nv, min(es.caret, len(nv)), editOther)
	}
}

func (rt *Runtime) editorUndo(id uint64, redo bool) {
	n, es, v := rt.editorOf(id)
	if n == nil || n.editor.locked() {
		return
	}
	from, to := &es.undo, &es.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	snap := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	*to = append(*to, editSnap{v, es.caret, es.anchor})
	es.known = snap.value
	es.caret, es.anchor = snap.caret, snap.anchor
	es.lastKind = editOther
	n.editor.value.Set(snap.value)
	if n.editor.onChange != nil {
		n.editor.onChange(snap.value)
	}
	rt.editorTouched(id)
}

// ---- keyboard ----

// editorVertical moves the caret by lines, keeping its horizontal position.
func (rt *Runtime) editorVertical(es *editState, v string, k input.Key) int {
	l, pr := es.layout, es.drawn
	if l == nil || len(l.Lines) == 0 {
		return es.caret
	}
	caret := pr.toShown(es.caret)
	if !es.havePrefX {
		es.prefX, _ = l.Caret(caret)
		es.havePrefX = true
	}
	step := 1
	if k == input.KeyPageUp || k == input.KeyPageDown {
		step = max(int(rt.viewH/l.LineHeight)-2, 1)
	}
	if k == input.KeyUp || k == input.KeyPageUp {
		step = -step
	}
	target := l.LineOf(caret) + step
	switch {
	case target < 0:
		return 0
	case target >= len(l.Lines):
		return len(v)
	}
	return pr.fromShown(l.PositionInLine(target, es.prefX))
}

// ---- mouse ----

func (rt *Runtime) editorHit(n *node, es *editState, ev *MouseEvent) int {
	if es.layout == nil {
		return es.caret
	}
	p := es.layout.HitTest(ev.LocalX-es.originX, ev.LocalY-es.originY)
	// The layout is of the text shown: the bullets, the text in its format, where
	// a click on a literal puts the caret before the slot after it, or the text
	// without its hidden syntax.
	return es.drawn.fromShown(p)
}

func (rt *Runtime) editorMouseDown(id uint64, ev *MouseEvent) {
	// A click types what is being composed first: the layout it hits shows it.
	rt.commitComposition()
	n, es, v := rt.editorOf(id)
	if n == nil {
		return
	}
	if ev.Button == input.ButtonRight {
		rt.editorContextPress(id, n, es, ev)
		return
	}
	if ev.Button != input.ButtonLeft {
		return
	}
	p := rt.editorHit(n, es, ev)
	now := rt.now()
	if now.Sub(es.lastClick) < 500*time.Millisecond && abs32(ev.X-es.lastX) < 4 && abs32(ev.Y-es.lastY) < 4 {
		es.clicks++
	} else {
		es.clicks = 1
	}
	es.lastClick, es.lastX, es.lastY = now, ev.X, ev.Y
	es.havePrefX = false
	es.wordA, es.wordB = 0, 0
	if rt.wordPress {
		es.clicks = 2 // a finger's long press selects the word, and its drag more words
	}
	switch {
	case es.clicks >= 2 && n.editor.password:
		// The words of a password are not shown, so a double-click selects it all.
		es.anchor, es.caret = 0, len(v)
	case es.clicks == 2 && n.editor.format != nil:
		// A word of a format is a group of slots between literals (see InputFormat.words).
		es.anchor, es.caret = n.editor.format.wordAt(v, p)
	case es.clicks == 2:
		es.anchor, es.caret = text.WordAt(v, p)
	case es.clicks >= 3:
		start := strings.LastIndexByte(v[:p], '\n') + 1
		end := strings.IndexByte(v[p:], '\n')
		if end < 0 {
			end = len(v)
		} else {
			end += p
		}
		es.anchor, es.caret = start, end
	case ev.Mods.Has(input.ModShift):
		es.caret = p
	default:
		es.caret, es.anchor = p, p
		es.dragging = true
	}
	if rt.wordPress && !n.editor.password && n.editor.format == nil {
		es.wordA, es.wordB = es.selection()
		es.dragging = true
	}
	rt.editorTouched(id)
}

// editorContextPress readies a field for the context menu a right press opens:
// the field takes focus, so the menu's commands reach it and focus comes back
// to it, and a press outside the selection moves the caret there, as in other
// Windows text boxes. A press inside the selection keeps it, for Cut and Copy.
func (rt *Runtime) editorContextPress(id uint64, n *node, es *editState, ev *MouseEvent) {
	if rt.focusID != id {
		rt.setFocus(id)
	}
	p := rt.editorHit(n, es, ev)
	if a, b := es.selection(); !es.hasSelection() || p < a || p > b {
		es.caret, es.anchor = p, p
		es.havePrefX = false
	}
	rt.editorTouched(id)
}

func (rt *Runtime) editorMouseMove(id uint64, ev *MouseEvent) {
	n, es, v := rt.editorOf(id)
	if n == nil || !es.dragging {
		return
	}
	p := rt.editorHit(n, es, ev)
	anchor, caret := es.anchor, p
	if es.wordA != es.wordB {
		anchor, caret = wordDrag(v, es.wordA, es.wordB, p)
	}
	if anchor != es.anchor || caret != es.caret {
		es.anchor, es.caret = anchor, caret
		rt.editorTouched(id)
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// ---- paint ----

// alignOffset returns how far right a single line of width text is moved in a field of
// width cw, for its alignment a. Start, and any alignment that is not Center or End,
// moves it not at all. A text wider than the field moves not at all either, since it
// scrolls.
func alignOffset(a Alignment, cw, width float32) float32 {
	room := max(cw-width, 0)
	switch a {
	case Center:
		return room / 2
	case End:
		return room
	}
	return 0
}

func (rt *Runtime) paintEditor(n *node, x, y, w float32, fg Color, opacity float32) {
	e := n.editor
	es := n.st.edit
	v := e.value.Peek()
	es.sync(v)
	s := &n.style
	pad := s.Padding
	be := s.borderEdges()
	cx, cy := x+pad.Left+be.Left, y+pad.Top+be.Top
	cw := max(w-pad.Left-pad.Right-be.Left-be.Right, 0)
	st := e.textStyle(n)
	wrap := cw + 0.01
	if !e.multiline {
		wrap = float32(math.Inf(1))
	}
	focused := rt.focusID == n.id
	// While an input method composes, the text shown has the composition at
	// the caret, and the caret is the input method's.
	composing := focused && rt.composing == n.id && es.comp.text != ""
	pr := rt.presentDrawn(n, v)
	// pos maps an offset of v to one of the text shown.
	pos := pr.toShown
	shown, at, caretAt, spans := pr.shown, 0, pos(es.caret), pr.spans
	if composing {
		shown, at = composedText(pr.shown, caretAt, es)
		caretAt = at + es.comp.cursor
		spans = shiftSpans(spans, at, len(shown)-len(pr.shown))
	}
	l := rt.text.LayoutSpans(shown, st, spans, wrap)
	es.layout, es.drawn = l, pr
	caretX, caretTop := l.Caret(caretAt)

	// A single-line text that fits is not scrolled: it sits at its alignment, and the
	// alignment is left out once the text is wider than the field, which scrolls instead.
	off := float32(0)
	if !e.multiline {
		// Keep the caret inside the field by scrolling the text sideways.
		const margin = 2
		switch {
		case l.Width <= cw:
			es.scrollX = 0
		case focused:
			if caretX-es.scrollX > cw-margin {
				es.scrollX = caretX - cw + margin
			}
			if caretX-es.scrollX < 0 {
				es.scrollX = caretX
			}
		}
		es.scrollX = min(max(es.scrollX, 0), max(l.Width-cw+margin, 0))
		off = alignOffset(e.align, cw, l.Width)
	} else {
		es.scrollX = 0
	}
	es.originX, es.originY = cx-x-es.scrollX+off, cy-y
	tx := cx + off - es.scrollX

	clip := !e.multiline
	if clip {
		rt.scene.PushClip(rt.px(scene.Rect{X: cx - 1, Y: y, W: cw + 2, H: n.lay.H}))
	}
	// The selection shows while the field's context menu has the focus too: its
	// Cut and Copy are of what shows.
	selected := (focused || rt.menuHeld == n.id) && !composing && es.hasSelection() &&
		(!e.selection.IsZero() || !e.selectionText.IsZero())
	// What is out of view is not drawn: only the lines in view, and a line more
	// on either side for glyphs that reach past their line. A long text that
	// scrolls in the field, such as a large paste, would otherwise send all of
	// its glyphs to the renderer in each frame.
	cull := rt.unculled == 0 && !rt.inGhost
	inView := func(r text.Rect) bool {
		return !cull || cy+r.Y < n.clip.Y+n.clip.H && cy+r.Y+r.H > n.clip.Y
	}
	from, to := 0, len(l.Lines)
	if cull {
		from, to = l.LinesIn(n.clip.Y-cy-l.LineHeight, n.clip.Y+n.clip.H-cy+l.LineHeight)
	}
	if shown != "" && len(spans) > 0 {
		// The backgrounds of the marks go under the selection, the glyphs over it.
		rt.text.DrawBackgroundsLines(&rt.scene, l, from, to, tx, cy, cw, rt.scale, 0, func(i int) text.RunPaint { return pr.runPaint(i, fg, opacity) })
	}
	if selected {
		a, b := es.selection()
		sel := e.selection.Alpha(opacity)
		rt.selRects = l.SelectionRects(pos(a), pr.endShown(b), rt.selRects[:0])
		for _, r := range rt.selRects {
			if !e.selection.IsZero() && inView(r) {
				rt.scene.AddQuad(scene.Quad{
					Bounds:     rt.px(scene.Rect{X: tx + r.X, Y: cy + r.Y, W: r.W, H: r.H}),
					Background: sel.scene(),
					Radii:      scene.Uniform(2 * rt.scale),
				})
			}
		}
	}
	pc := fg
	if !e.placeholderColor.IsZero() {
		pc = e.placeholderColor
	}
	var prompt string
	if !composing {
		prompt = e.prompt(v, focused)
	}
	if prompt != "" {
		endX, _ := l.Caret(len(shown))
		pl := rt.text.Layout(prompt, st, wrap)
		rt.text.Draw(&rt.scene, pl, tx+endX, cy, cw, rt.scale, 0, pc.Alpha(opacity).scene())
	}
	if shown == "" {
		if e.placeholder != "" && prompt == "" {
			pl := rt.text.Layout(e.placeholder, st, wrap)
			rt.text.Draw(&rt.scene, pl, tx, cy, cw, rt.scale, 0, pc.Alpha(opacity).scene())
		}
	} else {
		paint := func(i int) text.RunPaint { return text.RunPaint{Color: fg.Alpha(opacity).scene()} }
		if len(spans) > 0 {
			paint = func(i int) text.RunPaint {
				p := pr.runPaint(i, fg, opacity)
				p.Background = scene.Color{} // drawn under the selection, above
				return p
			}
		}
		rt.text.DrawRichLines(&rt.scene, l, from, to, tx, cy, cw, rt.scale, 0, paint)
		if selected && !e.selectionText.IsZero() {
			// The selected text is drawn again over its background, clipped to the
			// selection, in the selection's text color (HighlightText under high contrast).
			sel := func(int) text.RunPaint { return text.RunPaint{Color: e.selectionText.Alpha(opacity).scene()} }
			for _, r := range rt.selRects {
				if !inView(r) {
					continue
				}
				rt.scene.PushClip(rt.px(scene.Rect{X: tx + r.X, Y: cy + r.Y, W: r.W, H: r.H}))
				rt.text.DrawRichLines(&rt.scene, l, from, to, tx, cy, cw, rt.scale, 0, sel)
				rt.scene.PopClip()
			}
		}
	}

	if focused || rt.menuHeld == n.id {
		// The box the text is laid out in, as much of it as is in view.
		ch := max(n.lay.H-pad.Top-pad.Bottom-be.Top-be.Bottom, 0)
		box := scene.Rect{X: cx, Y: cy, W: cw, H: ch}.Intersect(n.clip)
		rt.textBox = textBox{box: box, x: tx, y: cy, size: text.LayoutSize(st.Size), lineHeight: l.LineHeight}
		if e.multiline {
			rt.textBox.wrap = wrap
		}
		rt.textBoxID = n.id
	}
	if focused {
		caret := rt.caretRect(tx+caretX, cy+caretTop, l.LineHeight, cx, cw)
		rt.textInput = caret
		if composing {
			rt.textInput = rt.paintComposition(l, es, at, tx, cy, fg.Alpha(opacity), caret)
		}
		rt.hasTextInput = true
		if es.reveal {
			es.reveal = false
			rt.reveal, rt.revealFrom = caret, n
		}
		if rt.caretVisible(es) {
			rt.scene.AddQuad(scene.Quad{Bounds: rt.px(caret), Background: fg.Alpha(opacity).scene()})
		}
	} else if rt.menuHeld == n.id && rt.ctxMenu != nil {
		// The field's context menu has the focus, which comes back to the field:
		// text input stays at the caret meanwhile, so that a phone keeps its
		// keyboard up while the menu is open.
		rt.textInput = rt.caretRect(tx+caretX, cy+caretTop, l.LineHeight, cx, cw)
		rt.hasTextInput = true
	}
	if clip {
		rt.scene.PopClip()
	}
}

// caretRect returns the caret at x, from top, h high: the caret's width,
// centered on x, but within the box of the text from left, w wide. At the start
// of a line, or after a line as wide as the box, half of a caret centered on x
// would lie outside the box, where the clip of a text area, or of a field's
// ancestor, cuts it: to no pixel at all where the box's edge falls at some
// fractions of a pixel.
func (rt *Runtime) caretRect(x, top, h, left, w float32) scene.Rect {
	cw := rt.caretWidth
	x = max(min(x-cw/2, left+w-cw), left)
	return scene.Rect{X: x, Y: top, W: cw, H: h}
}

// caretVisible implements blinking: on, then off, each for the system's blink
// time (530 ms by default), starting at the last activity or when the window was
// last activated, and solid after a while of neither or when the system's blink
// is off. While it blinks it
// schedules exactly the frames needed to toggle it. In a window that is not
// active the caret is hidden and nothing blinks, as a native text field does.
func (rt *Runtime) caretVisible(es *editState) bool {
	if rt.windowInactive {
		return false
	}
	on, next := rt.caretBlink(es.activity)
	if !next.IsZero() {
		// The frame at next must repaint the caret, so it is due, as an animated image is (see noteDue).
		rt.noteDue(next)
	}
	return on
}

// caretBlink returns whether a caret that blinks from activity is on at the last frame, and when
// it next changes: zero when it stays as it is. It blinks from the later of activity and the
// window's last activation (caretRestart). It is solid after caretBlinkStop without either, and
// when the system's blink is off.
func (rt *Runtime) caretBlink(activity time.Time) (on bool, next time.Time) {
	if rt.caretRestart.After(activity) {
		activity = rt.caretRestart
	}
	since := rt.lastFrame.Sub(activity)
	if since < 0 || since >= caretBlinkStop || rt.sys.CaretBlinkOff {
		return true, time.Time{}
	}
	blink := rt.sys.CaretBlink
	phase := int(since / blink)
	return phase%2 == 0, activity.Add(time.Duration(phase+1) * blink)
}

// revealCaret scrolls the vertical scroll containers around the caret, from the
// nearest out, so the caret rectangle is visible: a text area that scrolls its
// own text moves it into the text area's box, and a page that scrolls then
// moves that part of the text area into the window. It reports whether anything
// scrolled.
func (rt *Runtime) revealCaret() bool {
	n := rt.revealFrom
	r := rt.reveal
	rt.revealFrom = nil
	if n == nil {
		return false
	}
	const margin = 12
	moved := false
	for a := n.parent; a != nil; a = a.parent {
		if a.covers() {
			break // a dialog does not scroll what it is declared in, which is behind it
		}
		if a.style.OverflowY != OverflowScroll || a.st == nil {
			continue
		}
		// A container inside another one shows the caret in its own box, and the
		// outer one brings that into view. The outermost one also leaves out
		// what the window, or a box that clips it, cuts off.
		view := a.abs
		if !hasScrollYAncestor(a) {
			view = view.Intersect(a.clip)
		}
		var delta float32
		switch {
		case r.Y < view.Y+margin:
			delta = r.Y - (view.Y + margin)
		case r.Bottom() > view.Bottom()-margin:
			delta = r.Bottom() - (view.Bottom() - margin)
		}
		if delta == 0 {
			continue
		}
		maxY := max(a.lay.ContentH-a.lay.H, 0)
		to := min(max(a.st.targetY+delta, 0), maxY)
		if d := to - a.st.scrollY; d != 0 {
			moved = true
			r.Y -= d // the caret moves with the content
		}
		a.st.targetY, a.st.scrollY = to, to
	}
	return moved
}

// hasScrollYAncestor reports whether a node is inside a vertical scroll container,
// within the dialog it is in, if any.
func hasScrollYAncestor(n *node) bool {
	for a := n.parent; a != nil && !a.covers(); a = a.parent {
		if a.style.OverflowY == OverflowScroll && a.st != nil {
			return true
		}
	}
	return false
}
