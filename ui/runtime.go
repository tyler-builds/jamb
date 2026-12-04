package ui

import (
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tyler-builds/jamb/input"
	"github.com/tyler-builds/jamb/internal/layout"
	"github.com/tyler-builds/jamb/internal/scene"
	"github.com/tyler-builds/jamb/internal/text"
	"github.com/tyler-builds/jamb/internal/uihost"
)

type nodeKind uint8

const (
	kindDiv nodeKind = iota
	kindText
	kindIcon
	kindImage
	kindEditor
)

// nodeFlags mark what a div node needs from paint and hit testing beyond
// drawing itself. They are checked for every node on every repaint, so they
// live on the node: reading the element instead costs a cache miss per node.
type nodeFlags uint16

// nodeBits are the states of a node of the build under way.
type nodeBits uint8

const (
	// nodeFresh: the element did not exist before this build.
	nodeFresh nodeBits = 1 << iota
	// nodeReused: rebuilt in place by the build under way; retire has yet to deal
	// with oldKids.
	nodeReused
)

// fresh reports whether n's element did not exist before this build.
func (n *node) fresh() bool { return n.bits&nodeFresh != 0 }

// reused reports whether n was rebuilt in place by the build under way.
func (n *node) reused() bool { return n.bits&nodeReused != 0 }

const (
	flagOverlay      nodeFlags = 1 << iota // Overlay: painted and hit-tested from the overlay list
	flagOutside                            // has OnClickOutside
	flagList                               // a UniformList's or ListOf's scroll container
	flagExit                               // has Exit: paint records what a ghost of it needs
	flagDrag                               // has OnDrag: a press on it can start a drag
	flagDrop                               // has OnDrop: a drag can end over it
	flagRich                               // rich text with a clickable or hoverable segment
	flagNoDisplay                          // Display(false): the node and its subtree are not laid out, painted or focusable
	flagLayoutSpring                       // has a layout spring: paint springs it to its laid-out place (see layoutSpring)
	flagHeld                               // held content: it fades in and out with the box that holds it (see reflowSpec)
	flagMatched                            // has a Matched id: it can fly from where an element with the id was (see matchState)
	flagReplaced                           // left the tree and was replaced by the flight of its match: nothing of it is drawn
)

// nodeState is per-element state that survives rebuilds, keyed by element ID.
type nodeState struct {
	gridCols int // the column count last reported to OnGridColumns
	// size is the content size last reported to OnResize, and sized whether one was.
	size  [2]float32
	sized bool

	// imageStart is when an animated image was first drawn (see imageTexture).
	imageStart time.Time
	// fitSize is the device size a still image was last drawn at, and fitSizeAt
	// when it took that size (see fitImage).
	fitSize   [2]int
	fitSizeAt time.Time
	// canvas is a canvas's drawing (see paintCanvas).
	canvas *canvasState
	// sel is the selection of a selectable text (see Selectable).
	sel *textSelection
	// group is the selection of a SelectAcross element, across its selectable texts.
	group *groupSelection

	scrollX, scrollY float32
	targetX, targetY float32
	gen              uint32

	bg, border, fg Color
	animReady      bool

	edit     *editState
	focus    *FocusHandle  // default handle of a text field
	revealed *Signal[bool] // whether a masked text field shows its text (see Revealable)
	list     *listState    // rows of a UniformList's scroll container
	varList  *varState     // rows of a ListOf's scroll container
	anim     *animState    // progress of an Animate instance

	// Paint-only values the transitions last showed, and the times an
	// entrance or an exit began (zero when there is none).
	shown            visual
	enterAt, leaveAt time.Time
	// playAt is when the keyframes of Play began (zero when there are none),
	// and playKey is the key they began with.
	playAt  time.Time
	playKey any
	// enterDone and playDone run the OnDone of the entrance and of the
	// keyframes; they are cancelled when the element goes or the keyframes
	// restart.
	enterDone, playDone *timer
	// vel is the velocity of a spring's opacity, offset X and Y and scale,
	// per second (see Runtime.spring).
	vel [4]float32
	// baseX and baseY are where an element with an Exit was last painted,
	// before its own offset, so that its ghost is painted there.
	baseX, baseY float32
	// lay is the layout spring's state, made for an element that has one (see
	// layoutSpring).
	lay *layoutSpringState

	// The largest ink overhang and scale growth this element has had, kept
	// for an element with a Transition: its displayed values ease from the
	// old target, so the overhang must still cover them.
	overhang, growOverhang float32
}

// node is the realization of an element: style resolved, laid out and
// painted. Nodes are retained between frames; a component re-render replaces
// only the nodes of its own subtree.
type node struct {
	lay   layout.Node
	rt    *Runtime
	id    uint64
	kind  nodeKind
	bits  nodeBits  // nodeFresh and nodeReused
	flags nodeFlags // copied from the element so paint and hit testing need not load it
	// paintGen is the paint in which the node was last painted, and painted
	// lists the children it painted in that paint, in paint order. Only
	// painted nodes are hit. keepGen marks the focused node and its
	// ancestors, which are painted even when off screen. paintGen sits here,
	// beside the small fields, so that node stays in its size class (see
	// TestElementSizeClasses).
	paintGen uint32
	parent   *node
	children []*node
	order    []*node // paint order: children sorted by ZIndex
	// oldKids holds the children the node had before the build that rebuilt it in
	// place (see newNode), until retire has dealt with the ones that went. Between
	// builds it is empty.
	oldKids []*node

	div    *DivElement
	textEl *TextElement
	rich   *richText // set when textEl has segments or highlights
	// textPaint is what the last paint of a text drew, so that the next paint at
	// the same place takes its layout and its glyphs' atlas entries without
	// looking them up (see paintText). It checks what it holds against each paint,
	// so a rebuild in place keeps it, and retireNode recycles it.
	textPaint *paintedText
	icon      *IconElement
	img       *ImageElement
	editor    *editorElement
	st        *nodeState

	// owner is the innermost component instance that built this node;
	// boundary is set when this node is the root of an instance's output.
	owner    *componentInstance
	boundary *componentInstance
	key      string // the element's key (or its component's), for Find and Dump

	style Style
	ts    textStyle

	// Written by paint, read by hit testing. inOpacity and inFg are what its
	// parent passed down; with nodeState.baseX and baseY they let an exiting
	// element be painted where it was. opacity is the opacity it was drawn
	// with, its own included (see StyleOf).
	abs       scene.Rect
	hit       scene.Rect // the box hit testing uses; see paintNode
	clip      scene.Rect
	inOpacity float32
	opacity   float32
	inFg      Color
	scale     float32 // the element's own scale as drawn, read by StyleOf
	gen       uint32  // frame in which the node was built

	keepGen  uint32
	reuseGen uint32 // the build that last rebuilt the node in place (see newNode)
	painted  []*node
}

type textStyle struct {
	size       float32
	weight     FontWeight
	family     string
	lineHeight float32
	align      Alignment
}

func (ts textStyle) inherit(s *Style) textStyle {
	if s.FontSize != 0 {
		ts.size = s.FontSize
	}
	if s.FontWeight != 0 {
		ts.weight = s.FontWeight
	}
	if s.FontFamily != "" {
		ts.family = s.FontFamily
	}
	if s.LineHeight != 0 {
		ts.lineHeight = s.LineHeight
	}
	if s.TextAlign != 0 {
		ts.align = s.TextAlign
	}
	return ts
}

func (n *node) textStyle() text.Style {
	// The Text size setting scales the font, and the line height with it, since
	// the line height is a multiple of the size.
	st := text.Style{Family: n.ts.family, Size: n.ts.size * n.rt.textFactor, Weight: n.ts.weight, LineHeight: n.ts.lineHeight}
	if n.textEl != nil {
		st.MaxLines = n.textEl.maxLines
		st.NoWrap = n.textEl.noWrap
		st.Truncation = n.textEl.truncation
		st.Italic = n.textEl.italic
	}
	return st
}

// Measure implements layout.Measurer for leaves.
func (n *node) Measure(maxWidth float32) (float32, float32) {
	switch n.kind {
	case kindText:
		l := n.textLayout(maxWidth)
		return l.Width, l.Height
	case kindIcon:
		return n.icon.size, n.icon.size
	case kindImage:
		if n.img.src == nil {
			return 0, 0
		}
		return float32(n.img.src.width), float32(n.img.src.height)
	case kindEditor:
		return n.measureEditor(maxWidth)
	}
	return 0, 0
}

// Baseline implements layout.Baseliner: the baseline of a text's first line, or
// of a text field's.
func (n *node) Baseline(width float32) (float32, bool) {
	switch n.kind {
	case kindText:
		if width <= 0 {
			width = float32(math.Inf(1))
		}
		l := n.textLayout(width)
		if len(l.Lines) == 0 {
			return 0, false
		}
		return l.Lines[0].Baseline, true
	}
	return 0, false
}

// Overflows implements layout.Overflower: a text is drawn past its box where its
// lines are longer than the box is wide (a NoWrap text, an unbreakable word), so a
// scroll container around it can scroll to them.
func (n *node) Overflows() bool { return n.kind == kindText }

// MinContentWidth implements layout.MinContenter. Text wraps, and so does a text
// field: its min-content width is the room for fieldMinChars characters, so a field
// does not shrink to a letter in a shrinking row. The other kinds do not wrap.
func (n *node) MinContentWidth() (float32, bool) {
	if n.kind == kindEditor {
		return n.rt.text.Layout(fieldMinChars, n.editor.textStyle(n), float32(math.Inf(1))).Width + 2, true
	}
	if n.kind != kindText {
		return 0, false
	}
	var spans []text.Span
	if n.rich != nil {
		spans = n.rich.spans
	}
	return n.rt.text.MinContentWidth(n.textEl.text, n.textStyle(), spans)
}

// FrameStats describes the work done by the last Frame call.
type FrameStats struct {
	Nodes        int // live nodes in the tree
	Rendered     int // components (and composite elements) whose render function ran
	NodesBuilt   int // nodes created by those renders
	Restyled     int // nodes restyled in place (hover, press, focus)
	NodesLaidOut int // nodes whose children were re-positioned
	Measured     int // layout measurements that were not served from cache
	NodesPainted int // nodes painted (off-screen subtrees are culled and not counted)
	// Built reports whether the frame built the tree.
	Built bool
	// LaidOut reports whether the frame laid out the tree.
	LaidOut bool
	// Painted reports whether the frame painted the tree.
	Painted bool
	// BuildTime is the time the frame spent building the tree.
	BuildTime time.Duration
	// LayoutTime is the time the frame spent laying out the tree.
	LayoutTime time.Duration
	// PaintTime is the time the frame spent painting.
	PaintTime time.Duration
	// Quads is the number of quads drawn in the frame.
	Quads int
	// Glyphs is the number of glyphs drawn in the frame.
	Glyphs int
}

// Runtime turns a root render function into scenes and routes input to
// element handlers. The app package drives it; it has no platform or GPU
// dependencies, which also makes it usable headless in tests.
//
// A Runtime is not safe for concurrent use: call Frame and the input methods
// from one goroutine (the UI thread). Signals are the exception and may be
// set from anywhere.
type Runtime struct {
	// colorIcons holds the drawings of the icons that keep their own colors
	// (icons.KeepColors), by name and pixel size.
	colorIcons map[text.MaskKey]*scene.Texture

	rootEl *ComponentElement
	// pendingView is a view state kept across a jamb dev restart, applied
	// after the first layout (see devstate.go).
	pendingView *viewState
	// layers are the host's layers, attached after the app's root element
	// (see SetHostLayer and SetDefaultTitleBar).
	layers []*hostLayer
	// titleBarHeight is the height of the default title bar above the app's
	// root element, 0 without one, and titleBarText its title (see
	// SetDefaultTitleBar).
	titleBarHeight float32
	titleBarText   *Signal[string]
	rootInst       *componentInstance
	theme          *Theme   // the effective theme: the app's, or the high contrast one
	appTheme       *Theme   // the theme the app set with SetTheme
	strings        *Strings // the text the built-in controls show, complete (see SetStrings)
	// imageDue is when the next frame of a drawn animated image, or of a canvas's
	// blinking caret, is due; a frame at or after it repaints (see imageTexture
	// and noteDue).
	imageDue time.Time
	// themes is the light and dark theme the runtime follows the system with
	// (see SetThemes), or nil when the app has set one theme.
	themes *[2]*Theme
	sys    SystemSettings
	// textFactor scales the font size of text (see textStyle); caretWidth is the
	// width of the text caret in logical pixels. Both follow sys.
	textFactor  float32
	caretWidth  float32
	text        *text.System
	engine      layout.Engine
	scene       scene.Scene
	tree        *node
	byID        map[uint64]*node
	nodesReused int // nodes rebuilt in place (see newNode), for tests
	// textPaints holds the paintedTexts of retired text nodes, with their
	// buffers, for the next new text nodes (see newPaintedText).
	textPaints []*paintedText

	instances map[uint64]*componentInstance
	states    map[uint64]*nodeState
	gen       uint32

	viewW, viewH, scale float32 // the UI's own coordinates: device size divided by zoom

	// Zoom scales the whole UI. Inputs arrive in device-logical pixels
	// (devW × devH at devScale) and are divided by zoom.
	devW, devH, devScale float32
	zoom                 float32
	zoomKeys             bool
	onZoom               func(float32)
	wheelZoom            float32 // accumulated Ctrl+wheel delta
	pinchZoom            float32 // scale of a pinch that no element handled, not yet zoomed by a step (see Pinch)

	// Dirty components, appended from any goroutine.
	dirtyMu  sync.Mutex
	dirty    []*componentInstance
	hasDirty atomic.Bool
	// framePending coalesces wake-ups: many changes before the next frame
	// produce a single call to wake.
	framePending atomic.Bool
	// Functions queued by Post, run at the start of the next frame.
	postMu sync.Mutex
	posted []func()
	// queries are the Query entries of the window, made on first use (see query.go).
	queries *queryCache

	needLayout, needPaint bool
	animating             bool // something animates: the next frame must come
	// watchFired is set when reportLayout called an OnGridColumns or OnResize,
	// until the frame builds what it changed (see takeWatchFired).
	watchFired bool
	// reflowSnap snaps the layout springs to their places in the next frame's
	// paints: the window's size, zoom or text scale changed (see layoutSpring).
	// reflowSnapIn is above zero while painting inside a UniformList that has
	// just placed its rows with a new row height.
	reflowSnap   bool
	reflowSnapIn int
	// reflowStart reports that the last paint started a layout spring's
	// motion. It asks for the next frame only once the frame ends, so that a
	// paint the frame does again, once a UniformList has measured its rows,
	// can snap what the first one started.
	reflowStart bool
	// reflowAcc is the motion of the layout springs of the ancestors of the
	// node being painted (see layoutSpring).
	reflowAcc reflowMotion
	// reflowBox is the layout spring of the nearest ancestor of the node being
	// painted that has one, which held content fades in with (see reflowSpec).
	reflowBox *layoutSpringState
	// held is the held content that has left the tree, drawn by its box
	// while the box shrinks (see reflowSpec). noReuse is held content the
	// build under way hides, whose node is kept rather than rebuilt in place.
	held    []heldNode
	noReuse *node
	// match is the shared-element motion of the window: the elements with a
	// Matched id that came and went in the builds since the last paint, the
	// flights that paint draws after the rest of the window, and the last
	// element drawn with each id (see matchState). It is nil until an element
	// with a Matched id is built.
	match        *matchRuntime
	looping      bool                               // a repeating Animate runs: the next frame must come, but it never ends
	animInsts    []*componentInstance               // Animate instances that were running; re-rendered by the next Frame
	pausedAnims  map[*componentInstance]struct{}    // running Animate instances the last paint did not draw (see settleAnims)
	graceAnims   map[*componentInstance]struct{}    // Animate instances the last paint did not draw, given one more render first
	listStale    bool                               // a UniformList (or a strip whose extent changed) must rebuild before the frame ends
	layWatches   map[uint64]*node                   // the elements with OnGridColumns or OnResize, by node ID (see reportLayout)
	splitWatches map[*componentInstance]*splitWatch // the splits that size their panes from their length (see splitsResized)
	titleWatches map[*componentInstance]float32     // the title bars with a centered element, and the inset each rendered with (see titleBarsResized)
	toasts       []*toastEntry                      // the stack of toasts, oldest first (see Context.Toast)
	toastNext    uint64                             // the ID of the last toast made
	toastVer     *Signal[int]                       // changes when the stack changes; the Toaster renders it
	toastAt      time.Time                          // when the toasts last ran their time
	toastMax     int                                // how many toasts show at once (0: the default)
	toastRegion  uint64                             // the node ID of the toast region, 0 when none is shown
	toasters     map[*componentInstance]bool        // the Toasters mounted in this runtime's window
	focusReads   []*FocusHandle                     // the handles whose focus a render read (see FocusHandle.Focused)
	hasToaster   *Signal[bool]                      // len(toasters) > 0 (see Context.HasToaster)
	toasterFlip  bool                               // hasToaster changed during this frame's build
	toastWarned  bool                               // the warning for a toast without a Toaster has been reported
	toastReturn  uint64                             // the focus before the toast region took it (F6)
	scrolled     bool
	wake         func()
	warn         func(string)
	lastFrame    time.Time
	timers       []*timer // functions due at a time, run by Frame (see at)

	// motionDue is when the first delayed motion that the last paint drew
	// starts (see waitFor). staggers counts the elements that entered with a
	// Stagger under each parent in build staggerGen (see staggered).
	motionDue  time.Time
	staggers   map[staggerKey]int
	staggerGen uint32

	mouseX, mouseY float32
	mouseIn        bool
	hoverIDs       []uint64 // deepest first
	pressIDs       []uint64
	focusID        uint64
	// focusLink is 1 + the index of the link segment of the focused rich text
	// that has keyboard focus, or 0 when the element itself has it (see tabPlace).
	focusLink int
	blurring  uint64 // the element whose OnBlur is running, see setFocus
	blurTo    uint64 // where focus goes while blurring's OnBlur runs
	// keyboardModality is true when the last input was a key press and false
	// after a pointer press. FocusVisible styles show only while it is true.
	keyboardModality bool
	// windowInactive is set while the window is not the active window (see
	// WindowFocus). A text field's caret is then neither drawn nor blinked.
	windowInactive bool
	// caretRestart is when the window last became active (see WindowFocus): a
	// caret blinks from it when that is later than the caret's own activity, so a
	// caret that had stopped blinking blinks again when the user comes back.
	caretRestart time.Time
	// revealFocus asks the next paint to scroll the focused element into view
	// (set by Tab), in its nearest vertically scrolling ancestor.
	revealFocus bool
	// revealRows are the rows that asked to be scrolled into view by their next paint (see
	// DivElement.revealRow); the nodes are collected when they are built.
	revealRows []*node
	cursor     input.Cursor
	hitPath    []*node

	stats    FrameStats
	restyled int // restyles since the last frame (they happen during input handling)

	services       platformServices
	windowCtl      Window            // the app's window, see SetWindow
	nativeCaption  bool              // the platform runs the title-bar buttons' pointer clicks (see WindowArea)
	systemCaption  bool              // the desktop's frame has the caption buttons (see SetSystemCaption)
	clientOrigin   func() (x, y int) // the client area's top-left corner on the screen, in logical pixels (see screenOrigin)
	maximized      *Signal[bool]     // the window's state, read by Context.Window
	focused        *Signal[bool]
	memClipboard   string      // used when no platform clipboard is wired in
	memImage       image.Image // the image on that clipboard
	composing      uint64      // the editor an input method composes in (see composition)
	clock          func() time.Time
	captureID      uint64 // element receiving pointer moves while a button is held
	drag           dragState
	pendingFocus   uint64
	pendingHandles []*FocusHandle
	selRects       []text.Rect
	selReported    reportedSelection // see reportTextSelection
	selShown       uint64            // the SelectAcross element whose selection this paint shows (see shownSelectGroup)
	textInput      scene.Rect        // caret of the focused editor, logical pixels
	hasTextInput   bool
	reveal         scene.Rect
	revealFrom     *node
	sbHot          scrollbarID // scrollbar under the pointer
	hoverSeg       segRef      // rich text segment under the pointer
	pressSeg       segRef      // rich text segment the left button went down on
	sbDrag         scrollDrag
	sbScratch      []scrollbar

	// textBox is where the focused editor shows its text, as its paint
	// recorded it, for a window that lays the text out there (see
	// hostTextContext); textBoxID is the editor, 0 when none.
	textBox   textBox
	textBoxID uint64
	caretsFn  func(start, end int) []uihost.Caret // fieldCarets, made once

	// Floating overlays and click-outside listeners found by the last paint.
	overlays []overlayItem
	// overlayTmp is scratch space for paintOverlays, which moves nested overlays.
	overlayTmp []overlayItem
	outside    []*node
	// paintGen counts paints. unculled is above zero while painting inside a
	// scaled node, where the culling test (in unscaled coordinates) does not
	// apply, so nothing is culled there.
	paintGen uint32
	unculled int
	// Elements that left the tree while an exit animation runs, in the order
	// they left. inGhost is set while painting one, and marks what it adds.
	ghosts  []*node
	inGhost bool
	// Tooltip: the element the pointer rests on, the one showing a tooltip,
	// and when the candidate's delay ends. tipDismissed is a candidate that
	// Escape hid; it does not show again until the pointer moves to another.
	tipCandidate, tipShown, tipDismissed uint64
	// escapeDismissed is set when an Escape press closed an overlay or hid a
	// tooltip; that press's auto-repeats are then ignored, so holding Escape
	// closes one overlay, and the key reaches nothing else, until it is
	// pressed again.
	escapeDismissed bool
	tipAt           time.Time

	// Key bindings: keymap in add order, and the strokes of a chord in
	// progress, with the element that had focus when it started. swallowText
	// drops the text a consumed key would have typed (or, during a chord, keeps
	// it with the stroke).
	keymap      []Binding
	pending     []pendingStroke
	pendingAt   time.Time
	chordFocus  uint64
	swallowText bool

	// owner is the window this one belongs to, such as the main window of a floating
	// dock group, and ownerAt the component in it that this window's actions continue
	// from; followers are the windows that belong to this one (see follow.go).
	owner     *Runtime
	ownerAt   *componentInstance
	followers []*Runtime

	// A finger's long press on a text selects the word under it (see
	// hostLongPress). wordPress is set while its press is delivered, which the
	// text takes as a double click whose drag selects by words. touchSelect is
	// set from then until the finger lifts, when the text's context menu opens;
	// touchX and touchY are where the finger went down.
	wordPress, touchSelect bool
	touchX, touchY         float32
	// handles are the handles of a selection a finger made (see handles.go).
	handles handleState

	// Menus (see menu.go). ctxMenu is the open context menu. menuReturn is the
	// focus that the open menu chain returns to when it closes. pointerFocus is
	// the focus before the latest press, which a menu opened by the pointer
	// returns to. menuFn is a submenu's hover change, waiting until menuAt.
	// altArmed is set while Alt alone is held, so that its release focuses the
	// menu bar. menuHeld is the element a context menu returns focus to, whose
	// OnBlur waits while the menu has focus (see holdsBlur); heldBlur is set once
	// it has skipped one.
	ctxMenu      *contextMenu
	menuReturn   *FocusHandle
	pointerFocus uint64
	menuHeld     uint64
	heldBlur     bool
	menuAt       time.Time
	menuFn       func()
	altArmed     bool

	// Modals (see modal.go): the open ones, with the focus each returns to, and
	// the one whose initial focus is set once the next build is done.
	modals       []modalFrame
	pendingModal uint64
	// topModalGen, topModalOK and topModalNode cache the answer of topModal for
	// the build generation topModalGen (see topModal). topModalOK is cleared when
	// a modal mounts, closes or moves between runtimes.
	topModalGen  uint32
	topModalOK   bool
	topModalNode *node
	// windowFocus is the element in the window that had focus when F6 last left
	// the window for another region (see cycleRegions).
	windowFocus uint64
	// raised is the order in which the non-modal dialogs were last raised, by
	// their node IDs: a larger number is higher (see raiseDialog). raiseSeq is the
	// latest number given.
	raised   map[uint64]uint64
	raiseSeq uint64

	// acc is the accessibility tree's state (see access.go). It is nil until
	// the tree is first asked for, so a runtime without assistive technology
	// keeps none of it.
	acc *accessState
	// insp is the visual inspector's state while an inspector is attached to the
	// window (see inspect.go). It is nil otherwise, so a window without one pays
	// a nil check.
	insp *inspectState
}

// platformServices are platform capabilities the runtime uses when available. The
// app package wires them to the window; headless runtimes (tests) work
// without them, with an in-process clipboard.
type platformServices struct {
	Clipboard    func() (string, bool)
	SetClipboard func(string)
	// ClipboardImage and SetClipboardImage read and replace the clipboard's
	// image (see Context.ClipboardImage).
	ClipboardImage    func() (image.Image, bool)
	SetClipboardImage func(image.Image)
	HasClipboardImage func() bool
	// WakeAt schedules a frame at a future time (caret blinking).
	WakeAt func(time.Time)
	// OpenURL opens a URL with the system (see Context.OpenURL).
	OpenURL func(string) error
	// CancelComposition tells the input method to drop what it is composing
	// (see commitComposition).
	CancelComposition func()
}

// hostSetServices connects platform capabilities.
func (rt *Runtime) hostSetServices(s platformServices) {
	s.OpenURL = rt.services.OpenURL
	s.ClipboardImage, s.SetClipboardImage = rt.services.ClipboardImage, rt.services.SetClipboardImage
	s.HasClipboardImage = rt.services.HasClipboardImage
	s.CancelComposition = rt.services.CancelComposition
	rt.services = s
}

func (rt *Runtime) clipboard() (string, bool) {
	if rt.services.Clipboard != nil {
		return rt.services.Clipboard()
	}
	return rt.memClipboard, rt.memClipboard != ""
}

func (rt *Runtime) setClipboard(s string) {
	if rt.services.SetClipboard != nil {
		rt.services.SetClipboard(s)
		return
	}
	rt.memClipboard, rt.memImage = s, nil
}

func (rt *Runtime) clipboardImage() (image.Image, bool) {
	if rt.services.ClipboardImage != nil {
		return rt.services.ClipboardImage()
	}
	return rt.memImage, rt.memImage != nil
}

func (rt *Runtime) hasClipboardImage() bool {
	if rt.services.HasClipboardImage != nil {
		return rt.services.HasClipboardImage()
	}
	return rt.memImage != nil
}

func (rt *Runtime) setClipboardImage(img image.Image) {
	if rt.services.SetClipboardImage != nil {
		rt.services.SetClipboardImage(img)
		return
	}
	rt.memClipboard, rt.memImage = "", img
}

func (rt *Runtime) wakeAt(t time.Time) {
	if rt.services.WakeAt != nil {
		rt.services.WakeAt(t)
	}
}

// hostTextInputRect returns the caret of the focused text editor in logical
// pixels, so the platform can place input-method windows next to it. A focused
// element that takes the composition itself gives its own caret (see
// IME.Caret), and one that takes typed text and says what it holds, as a
// one-time code input does (see typedText), its box: a web page shows a phone's
// keyboard only while there is text input.
func (rt *Runtime) hostTextInputRect() (scene.Rect, bool) {
	r, ok := rt.textInput, rt.hasTextInput
	if n := rt.hookFocused(); n != nil && n.div.ime.Caret != nil {
		c := n.div.ime.Caret()
		r, ok = scene.Rect{X: n.abs.X + c.X, Y: n.abs.Y + c.Y, W: c.W, H: c.H}, true
	} else if n := rt.byID[rt.focusID]; !ok && n != nil && n.div != nil && n.div.watch != nil && n.div.watch.typed != nil {
		r, ok = n.abs, true
	}
	z := rt.zoom
	return scene.Rect{X: r.X * z, Y: r.Y * z, W: r.W * z, H: r.H * z}, ok
}

// NewRuntime creates a runtime for the given root render function.
func NewRuntime(root func(ctx *Context) Element, theme *Theme, ts *text.System) *Runtime {
	if theme == nil {
		theme = DarkTheme()
	}
	if ts == nil {
		ts = text.NewSystem()
	}
	rt := &Runtime{
		rootEl:     Component(root),
		theme:      theme,
		appTheme:   theme,
		strings:    englishStrings(),
		sys:        SystemSettings{TextScale: 100, CaretBlink: defaultCaretBlink, CaretWidth: 1},
		textFactor: 1,
		toastVer:   NewSignal(0),
		hasToaster: NewSignal(false),
		caretWidth: defaultCaretWidth,
		text:       ts,
		maximized:  NewSignal(false),
		focused:    NewSignal(false),
		byID:       map[uint64]*node{},
		instances:  map[uint64]*componentInstance{},
		states:     map[uint64]*nodeState{},
		keymap:     DefaultBindings(), // first, so bindings added later win at the same depth
		scale:      1,
		paintGen:   1, // nodes start at 0, so none counts as painted before the first paint
		devScale:   1,
		zoom:       1,
		zoomKeys:   true,
		warn:       func(s string) { fmt.Fprintln(os.Stderr, "jamb:", s) },
	}
	announceRuntime(rt)
	return rt
}

// hostSetWakeFunc registers the function called (from any goroutine) when the
// runtime needs a new frame. It is called at most once between frames.
func (rt *Runtime) hostSetWakeFunc(fn func()) { rt.wake = fn }

// SetWarnFunc replaces where non-fatal warnings (such as duplicate keys) go.
// The default prints to stderr.
func (rt *Runtime) SetWarnFunc(fn func(string)) { rt.warn = fn }

func (rt *Runtime) requestFrame() {
	if rt.framePending.CompareAndSwap(false, true) && rt.wake != nil {
		rt.wake()
	}
}

// Post runs fn on the UI thread at the start of the next frame and requests
// that frame. Safe from any goroutine: background work hands results to the
// UI this way.
func (rt *Runtime) Post(fn func()) {
	rt.postMu.Lock()
	rt.posted = append(rt.posted, fn)
	rt.postMu.Unlock()
	rt.requestFrame()
}

// runPosted runs the functions queued by Post, in the order they were posted.
func (rt *Runtime) runPosted() {
	rt.postMu.Lock()
	fns := rt.posted
	rt.posted = nil
	rt.postMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (rt *Runtime) enqueueDirty(inst *componentInstance) {
	rt.dirtyMu.Lock()
	rt.dirty = append(rt.dirty, inst)
	rt.dirtyMu.Unlock()
	rt.hasDirty.Store(true)
	rt.requestFrame()
}

// SetViewport sets the window size in logical pixels and the device scale.
func (rt *Runtime) SetViewport(w, h, scale float32) {
	if w == rt.devW && h == rt.devH && scale == rt.devScale {
		return
	}
	if h < rt.devH {
		// The window got shorter, as a page does when a phone's keyboard comes up
		// over it: the focused field's caret is scrolled back into view.
		if _, es, _ := rt.editorOf(rt.focusID); es != nil {
			es.reveal = true
		}
	}
	rt.devW, rt.devH, rt.devScale = w, h, scale
	rt.applyZoom()
}

func (rt *Runtime) applyZoom() {
	rt.viewW, rt.viewH = rt.devW/rt.zoom, rt.devH/rt.zoom
	rt.scale = rt.devScale * rt.zoom
	rt.needLayout = true
	rt.reflowSnap = true // what the new size moves is not a change to animate
	// Overlays are sized against the window, so a resize can change them
	// even when nothing around them changed.
	for _, n := range rt.byID {
		if n.div != nil && n.div.overlay != 0 {
			rt.invalidateLayout(n)
		}
	}
}

// ZoomLevels are the steps used by ZoomIn, ZoomOut and the shortcuts.
var ZoomLevels = []float32{0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3}

// Zoom returns the UI scale factor (1 = 100%).
func (rt *Runtime) Zoom() float32 { return rt.zoom }

// SetZoom scales the whole UI, clamped to 50%–300%. Text and shapes are
// re-rendered at the new size, so they stay sharp.
func (rt *Runtime) SetZoom(z float32) {
	if rt.owner != nil {
		rt.owner.SetZoom(z)
		return
	}
	z = min(max(z, ZoomLevels[0]), ZoomLevels[len(ZoomLevels)-1])
	if z == rt.zoom {
		return
	}
	rt.zoom = z
	rt.applyZoom()
	rt.hostInvalidateAll() // components that show the zoom level re-render
	if rt.onZoom != nil {
		rt.onZoom(z)
	}
	rt.requestFrame()
	rt.lookChanged()
}

// ZoomIn and ZoomOut move to the next zoom level; ResetZoom returns to 100%.
func (rt *Runtime) ZoomIn() { rt.zoomStep(+1) }

// ZoomOut makes the content one step smaller.
func (rt *Runtime) ZoomOut() { rt.zoomStep(-1) }

// ResetZoom returns the content to 100 percent.
func (rt *Runtime) ResetZoom() { rt.SetZoom(1) }

func (rt *Runtime) zoomStep(dir int) {
	for i, z := range ZoomLevels {
		if dir > 0 && z > rt.zoom+0.001 {
			rt.SetZoom(z)
			return
		}
		if dir < 0 && z >= rt.zoom-0.001 && i > 0 {
			rt.SetZoom(ZoomLevels[i-1])
			return
		}
	}
}

// SetZoomShortcuts enables (default) or disables the built-in Ctrl+= /
// Ctrl+- / Ctrl+0 keys and Ctrl+wheel zooming.
func (rt *Runtime) SetZoomShortcuts(on bool) { rt.zoomKeys = on }

// hostOnZoom registers fn to be called after the zoom changes, so an app
// can remember it.
func (rt *Runtime) hostOnZoom(fn func(float32)) { rt.onZoom = fn }

// hostInvalidate forces the next Frame to repaint even if nothing changed.
func (rt *Runtime) hostInvalidate() {
	rt.needPaint = true
	rt.requestFrame()
}

// hostFontsChanged lays out every element again, after a font arrived that
// text was drawn without (see text.System.OnFontLoaded): text measures
// differently in it.
func (rt *Runtime) hostFontsChanged() {
	for _, n := range rt.byID {
		n.lay.Invalidate()
	}
	rt.needLayout, rt.needPaint = true, true
	rt.requestFrame()
}

// hostInvalidateAll re-renders every component on the next frame. Used for
// benchmarking the worst case; applications should rely on signals instead.
func (rt *Runtime) hostInvalidateAll() {
	for _, inst := range rt.instances {
		inst.invalidate()
	}
}

// SetTheme switches the theme and re-renders all components.
func (rt *Runtime) SetTheme(t *Theme) {
	if rt.owner != nil {
		rt.owner.SetTheme(t)
		return
	}
	rt.themes = nil
	rt.appTheme = t
	rt.applyTheme()
	rt.hostInvalidateAll()
	rt.lookChanged()
}

// SetThemes makes the runtime follow the system's app mode: it uses dark while
// the system is in dark mode (SystemSettings.Dark), and light otherwise, and
// switches when the setting changes. SetTheme stops following and sets one
// theme. Under high contrast the high contrast theme is built from the one in use.
func (rt *Runtime) SetThemes(light, dark *Theme) {
	if rt.owner != nil {
		rt.owner.SetThemes(light, dark)
		return
	}
	rt.themes = &[2]*Theme{light, dark}
	rt.applyTheme()
	rt.hostInvalidateAll()
	rt.lookChanged()
}

// SetStrings sets the text the built-in controls show and announce, and re-renders all
// components. Fields that s leaves empty show the English text (see Strings). A nil s
// is English. A new runtime is English until SetStrings is called.
func (rt *Runtime) SetStrings(s *Strings) {
	if rt.owner != nil {
		rt.owner.SetStrings(s)
		return
	}
	rt.strings = completeStrings(s)
	rt.hostInvalidateAll()
	rt.lookChanged()
}

// AppTheme returns the theme the app set with SetTheme. Under high contrast the
// active theme is the high contrast one, so this is the theme to show as chosen.
func (rt *Runtime) AppTheme() *Theme { return rt.appTheme }

// Theme returns the active theme.
func (rt *Runtime) Theme() *Theme { return rt.theme }

// hostCursor returns the cursor for the element under the pointer.
func (rt *Runtime) hostCursor() input.Cursor { return rt.cursor }

// Stats returns statistics about the last frame.
func (rt *Runtime) Stats() FrameStats { return rt.stats }

// NeedsFrame reports whether something changed since the last Frame. An
// animation waiting out its Delay asks for no frame: the window is woken when
// it is due.
func (rt *Runtime) NeedsFrame() bool {
	return rt.looping || rt.busy()
}

// FrameRequested reports whether a frame is wanted now: NeedsFrame, or a
// wake-up requested since the last Frame began (by Post, a change made from
// another goroutine, or a timer). Frame statistics use it to tell a frame that
// followed at once from one that came after an idle gap.
func (rt *Runtime) FrameRequested() bool {
	return rt.framePending.Load() || rt.NeedsFrame()
}

// Settled reports whether the UI has come to rest: nothing changed since the
// last Frame, nothing animates toward an end, and no animation waits out its
// Delay or has an OnDone still to run. Repeating animations (see
// Animation.Repeat) never end, so they do not count; NeedsFrame still reports
// them.
func (rt *Runtime) Settled() bool {
	return !rt.busy() && !rt.delayed()
}

// busy reports whether the next frame has work to do.
func (rt *Runtime) busy() bool {
	return rt.rootInst == nil || rt.animating || rt.needLayout || rt.needPaint || rt.hasDirty.Load()
}

// delayed reports whether an animation waits to start or to report its end:
// a drawn motion in its delay, or a pending delay or OnDone timer.
func (rt *Runtime) delayed() bool {
	if !rt.motionDue.IsZero() {
		return true
	}
	for _, tm := range rt.timers {
		if tm.motion {
			return true
		}
	}
	return false
}

// Frame brings the scene up to date, as the window host does before it draws.
// Each stage does only the work its inputs require: dirty components re-render
// and rebuild just their subtrees, layout revisits only invalidated or resized
// subtrees, and an idle frame keeps the retained scene untouched. The window host
// draws the scene that a frame brings up to date (see runtimeHost.Frame).
func (rt *Runtime) Frame(now time.Time) {
	rt.frame(now)
}

// frame is Frame, and returns the scene that the host draws.
func (rt *Runtime) frame(now time.Time) *scene.Scene {
	rt.framePending.Store(false)
	continuing := rt.animating || rt.looping // the last frame's paint or animations asked for another
	rt.animating, rt.looping = false, false
	dt := float32(0.016)
	if !rt.lastFrame.IsZero() {
		// Never negative: a clock that steps back would make the easing factors
		// (and so the colors) infinite or NaN, and nothing would ever settle.
		dt = min(max(float32(now.Sub(rt.lastFrame).Seconds()), 0), 0.1)
	}
	rt.lastFrame = now
	rt.stats = FrameStats{Restyled: rt.restyled}
	rt.restyled = 0

	rt.runPosted()
	if !rt.imageDue.IsZero() && !now.Before(rt.imageDue) {
		rt.needPaint = true
	}
	if !rt.motionDue.IsZero() && !now.Before(rt.motionDue) {
		rt.needPaint = true // a delayed motion starts
	}
	rt.expirePending(now)
	rt.runTimers(now, false)
	rt.tickToasts(now)
	rt.announceToasts(now)
	rt.wakeToasts(now)
	if rt.tipCandidate != 0 && rt.tipShown != rt.tipCandidate && rt.tipCandidate != rt.tipDismissed && !now.Before(rt.tipAt) {
		rt.showTip(rt.tipCandidate)
	}
	if rt.menuFn != nil && !now.Before(rt.menuAt) {
		fn := rt.menuFn
		rt.menuFn = nil
		fn()
	}
	// Animations that were running re-render now, once per frame. They are not
	// invalidated while rendering, which would loop within this frame.
	for _, inst := range rt.animInsts {
		inst.invalidate()
	}
	rt.animInsts = nil
	if rt.rootInst == nil || rt.hasDirty.Load() {
		rt.buildDirty()
		// A Toaster mounted or removed by this build re-renders the components that read
		// HasToaster before it, so the frame does not show them out of date.
		if rt.toasterFlip && rt.hasDirty.Load() {
			rt.buildDirty()
		}
		rt.toasterFlip = false
	}
	// Focus requests resolve now, against the freshly built tree. A "nothing
	// focused" handle (id 0) clears focus.
	focusWas := rt.focusID
	for _, h := range rt.pendingHandles {
		if h.pending && h.rt == rt && (h.none || rt.byID[h.id] != nil) {
			h.pending = false
			rt.setFocus(h.id)
		}
	}
	rt.pendingHandles = slices.DeleteFunc(rt.pendingHandles, func(h *FocusHandle) bool { return !h.pending })
	if rt.focusID != focusWas && rt.hasDirty.Load() {
		// The components that show focus (a field's caret, a toolbar that reads
		// FocusHandle.Focused) show the focus it moved to in this frame.
		rt.buildDirty()
	}
	relayout := rt.needLayout
	if rt.needLayout {
		rt.layout()
	}
	// A split sizes its panes from its own length, and a title bar places its centered element
	// from its sides, so one whose length or sides changed in this layout renders again before
	// the frame is painted (see layoutWatchesResized), as does what an OnResize or an
	// OnGridColumns changed.
	for i := 0; i < 2 && relayout && rt.layoutChanged(); i++ {
		if rt.hasDirty.Load() {
			rt.buildDirty()
		}
		rt.layout()
	}
	if rt.takeWatchFired() {
		rt.listStale = true // still changing: built after the paint, before the frame ends
	}
	if v := rt.pendingView; v != nil && rt.tree != nil {
		rt.pendingView = nil
		rt.applyView(v)
	}
	rt.layoutPreview()
	// A drag near a scroll container's edge scrolls it; the target under the
	// pointer is found again once the content has moved.
	dragScrolled := rt.autoscrollDrag(dt)
	painted := rt.needPaint || continuing || rt.animating || rt.looping
	if painted {
		rt.paintFrame(dt)
	}
	if dragScrolled {
		rt.dropOver()
	}
	if painted && rt.reportTextSelection() {
		rt.listStale = true // what the OnTextSelect changed is built and painted in this frame
	}
	// A UniformList whose visible rows are missing (or whose row height was
	// just measured) rebuilds now, so no frame is returned with gaps.
	for i := 0; i < 2 && rt.listStale; i++ {
		rt.listStale = false
		if rt.hasDirty.Load() {
			rt.buildDirty()
		}
		if rt.needLayout {
			rt.layout()
			if rt.takeWatchFired() {
				rt.listStale = true
			}
		}
		rt.paintFrame(0)
		painted = true
	}
	if relayout || rt.scrolled {
		// Content may have moved under a stationary pointer.
		rt.scrolled = false
		rt.updateHover()
	}
	rt.settleAnims(painted)
	if painted {
		rt.reflowSnap = false // the frame of the change is drawn
	}
	if rt.reflowStart {
		// The last paint started a layout spring's motion; the next frame steps it.
		rt.animating, rt.reflowStart = true, false
	}
	rt.wakeForDue()
	rt.publishAccess()
	rt.stats.Nodes = len(rt.byID)
	rt.stats.Quads, rt.stats.Glyphs = len(rt.scene.Quads), len(rt.scene.Glyphs)
	rt.text.EndFrame()
	return &rt.scene
}

// wakeForDue asks the window again for a frame at the next time that something
// waits for: a timer (see Context.After), the next frame of an animated image or
// of a caret's blink, a delayed motion, a tooltip, a menu's hover change, or the
// end of a chord. A window keeps only the earliest wake-up it was asked for (see
// platform.Window.WakeAt): one asked for a caret's blink and then for an earlier
// timer, such as a search's debounce, wakes for the timer and has forgotten the
// blink, which would stop until something else drew a frame.
func (rt *Runtime) wakeForDue() {
	var next time.Time
	note := func(t time.Time) {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	for _, tm := range rt.timers {
		note(tm.at)
	}
	note(rt.imageDue)
	note(rt.motionDue)
	if rt.tipCandidate != 0 && rt.tipShown != rt.tipCandidate && rt.tipCandidate != rt.tipDismissed {
		note(rt.tipAt)
	}
	if rt.menuFn != nil {
		note(rt.menuAt)
	}
	if len(rt.pending) > 0 {
		note(rt.pendingAt.Add(chordTimeout))
	}
	if !next.IsZero() {
		rt.wakeAt(next)
	}
}

// buildDirty re-renders the dirty components and accumulates the time spent.
func (rt *Runtime) buildDirty() {
	t0 := time.Now()
	rt.rebuildDirty()
	rt.stats.Built = true
	rt.stats.BuildTime += time.Since(t0)
}

// layout computes the layout of the whole tree.
func (rt *Runtime) layout() {
	t0 := time.Now()
	rt.markAccess()
	// The default title bar, if there is one, takes the top of the window: the
	// app's root element is laid out in the rest (see SetDefaultTitleBar).
	rt.engine.Compute(&rt.tree.lay, rt.viewW, max(rt.viewH-rt.titleBarHeight, 0))
	rt.tree.lay.Y = rt.titleBarHeight
	rt.needLayout, rt.needPaint = false, true
	rt.reportLayout()
	rt.stats.LaidOut = true
	rt.stats.LayoutTime += time.Since(t0)
	rt.stats.NodesLaidOut += rt.engine.Arranged
	rt.stats.Measured += rt.engine.Measured
}

// paintFrame paints the scene and repaints once if a text field's caret
// asked for its scroll container to move.
func (rt *Runtime) paintFrame(dt float32) {
	t0 := time.Now()
	rt.markAccess() // paint moves nodes (scrolling) and records which are drawn
	rt.hasTextInput, rt.textBoxID = false, 0
	rt.imageDue = time.Time{} // the animated images drawn now set it again
	// So do the delayed motions.
	rt.motionDue = time.Time{}
	rt.paint(dt)
	if rt.revealCaret() {
		rt.paint(0) // the caret's scroll container moved; repaint at the new offset
	}
	rt.needPaint = false
	rt.stats.Painted = true
	rt.stats.PaintTime += time.Since(t0)
}

// ---- identity ----

func mix(a, b uint64) uint64 {
	z := a ^ (b + 0x9e3779b97f4a7c15 + (a << 6) + (a >> 2))
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func hashString(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

// typeTag distinguishes element types so that an element replaced by one of
// a different type at the same position starts with fresh state.
func typeTag(e Element) uint64 {
	switch e.(type) {
	case *DivElement:
		return 1
	case *TextElement:
		return 2
	case *IconElement:
		return 3
	case *ImageElement:
		return 4
	case *ComponentElement:
		return 5
	case *ButtonElement:
		return 6
	case *TextInputElement:
		return 7
	case *TextAreaElement:
		return 8
	case *editorElement:
		return 9
	case *UniformListElement:
		return 11
	case *AnimateElement:
		return 12
	case *ListElement:
		return 13
	}
	return 10
}

// childID derives a child's identity from its parent, its type and either
// its key or (when unkeyed) its position among its siblings.
func childID(parent uint64, index int, e Element) uint64 {
	if c, ok := e.(*ComponentElement); ok && c.retain != nil {
		// A retained component answers to its key wherever it is built (see retain.go).
		return mix(hashString(c.retain.key), 0x7e7a)
	}
	if k, ok := e.(keyed); ok {
		if key := k.elementKey(); key != "" {
			return mix(mix(parent, hashString(key)|1<<63), typeTag(e))
		}
	}
	return mix(mix(parent, uint64(index)+1), typeTag(e))
}

// expandedID is the ID of the element produced by a component or expander.
func expandedID(id uint64) uint64 { return mix(id, 0x5eed) }

const rootID = 0x600d

func (rt *Runtime) state(id uint64) *nodeState {
	st := rt.states[id]
	if st == nil {
		st = &nodeState{}
		rt.states[id] = st
	}
	st.gen = rt.gen
	return st
}

// claimed reports whether id was already used in this frame's build (which
// means two siblings share a key).
func (rt *Runtime) claimed(id uint64) bool {
	if n := rt.byID[id]; n != nil && n.gen == rt.gen {
		return true
	}
	if inst := rt.instances[id]; inst != nil && inst.gen == rt.gen {
		return true
	}
	return false
}

// ---- build ----

// rebuildDirty re-renders dirty instances, outermost first, and splices
// their new subtrees into the retained tree.
func (rt *Runtime) rebuildDirty() {
	rt.gen++
	rt.markAccess()
	rt.hasDirty.Store(false)
	rt.dirtyMu.Lock()
	queue := rt.dirty
	rt.dirty = nil
	rt.dirtyMu.Unlock()

	if rt.rootInst == nil {
		rt.rootInst = rt.instance(rootID, rt.rootEl, nil, nil, rt.rootTextStyle())
		rt.setTree(rt.rootInst.root)
		rt.needLayout = true
		return
	}
	// Outermost first: re-rendering a parent re-renders its children anyway,
	// which clears their dirty flags so they are skipped below.
	sort.SliceStable(queue, func(i, j int) bool { return queue[i].depth < queue[j].depth })
	for _, inst := range queue {
		inst.queued.Store(false) // a change from now on queues it again
		if inst.disposed || inst.parked || inst.rt != rt {
			continue // parked, or moved to another runtime, since it was queued (see retain.go)
		}
		if !inst.dirty.Load() && inst.check.Swap(false) {
			// Only Computeds it read may have changed: it re-renders if one did.
			// One that changed makes its other readers dirty too, and they are
			// in this queue, since it told them it may have changed.
			inst.refreshDeps()
		}
		if inst.dirty.Load() {
			rt.rerender(inst)
		}
	}
	if rt.focusID != 0 && rt.byID[rt.focusID] == nil {
		rt.focusID, rt.focusLink = 0, 0
		rt.focusMoved()
	}
	if rt.composing != 0 && rt.byID[rt.composing] == nil {
		// The field went away while an input method composed in it.
		rt.composing = 0
		if rt.services.CancelComposition != nil {
			rt.services.CancelComposition()
		}
	}
	rt.moveFocusOutOfHidden()
	if id := rt.pendingFocus; id != 0 {
		rt.pendingFocus = 0
		if rt.byID[id] != nil {
			rt.setFocus(id)
		}
	}
	if id := rt.pendingModal; id != 0 {
		rt.pendingModal = 0
		if n := rt.byID[id]; n != nil {
			if f := rt.modalFocus(n); f != 0 {
				rt.setFocus(f)
			}
		}
	}
}

func (rt *Runtime) rootTextStyle() textStyle {
	return textStyle{size: rt.theme.FontSize, weight: FontRegular}
}

// setTree makes n the tree's root node, with the host layer attached to it.
func (rt *Runtime) setTree(n *node) {
	rt.tree = n
	rt.attachLayer()
}

// emptyDiv realizes components whose output is nil.
var emptyDiv = Div().Absolute()

// rerender re-runs one instance and replaces its subtree in place.
func (rt *Runtime) rerender(inst *componentInstance) {
	if inst == rt.rootInst {
		inst.inh = rt.rootTextStyle()
	}
	old := inst.root
	if inst.parentNode == nil && inst != rt.drag.preview {
		// The tree's root is rebuilt: the host layer leaves the old one first,
		// and setTree attaches it to the new one.
		rt.detachLayer()
	}
	rt.renderInstance(inst)
	n := inst.root
	if inst == rt.drag.preview {
		// The drag preview hangs off no node, so it is laid out on its own.
		rt.drag.previewStale = true
		return
	}
	// An owner whose output is this instance's output (a UniformList returned
	// directly from a component) realized to the same node. It has to follow
	// the new one, or its next rebuild cannot find the node in its parent. A keyed
	// owner's key goes with it, as the first build gave it, so that a keyed
	// composite (a chart) keeps answering to its key when a component inside it
	// renders again.
	for o := inst.parent; o != nil && o.root == old; o = o.parent {
		o.root = n
		if k, ok := o.el.(keyed); ok && n.key == "" {
			n.key = k.elementKey()
		}
	}
	if p := inst.parentNode; p == nil {
		rt.setTree(n)
	} else {
		// Instances always realize to exactly one node, so the new subtree
		// takes the old one's slot without touching any sibling.
		i := slices.Index(p.children, old)
		p.children[i] = n
		p.lay.Children[i] = &n.lay
		rt.reorder(p)
		rt.invalidateLayout(p)
	}
	rt.needLayout = true
}

// renderInstance runs inst and rebuilds its subtree from the output,
// disposing whatever the previous output had that the new one does not.
func (rt *Runtime) renderInstance(inst *componentInstance) {
	oldRoot := inst.root
	oldChildren := inst.children
	inst.children = nil
	inst.render()
	id := expandedID(inst.id)
	inst.root = rt.buildNode(inst.out, inst.parentNode, id, inst.depth, inst.inh, inst)
	rt.adoptOutput(inst, id, oldRoot, oldChildren)
}

// adoptOutput finishes renderInstance once the instance's output is built: it
// gives an instance that rendered nothing its slot, and retires the old output
// and the children that were not built again. It is not inlined (see buildDiv).
//
//go:noinline
func (rt *Runtime) adoptOutput(inst *componentInstance, id uint64, oldRoot *node, oldChildren []*componentInstance) {
	if inst.root == nil {
		// A component that renders nothing still owns a slot: an inert,
		// absolutely positioned, zero-size node that takes no part in flex
		// layout, gaps, painting or hit testing.
		inst.root = rt.newNode(kindDiv, id, inst.parentNode, inst)
		inst.root.div = emptyDiv
		inst.root.style = emptyDiv.style
		inst.root.lay.Style = emptyDiv.style.layoutStyle(0)
	}
	inst.root.boundary = inst
	if k, ok := inst.el.(keyed); ok && inst.root.key == "" {
		inst.root.key = k.elementKey() // keep answering to the component's key after re-renders
	}
	for _, c := range oldChildren {
		switch {
		case c.rt != rt:
			// Taken by another runtime (see retain.go): it is no longer this one's.
		case c.retain != nil && c.gen == rt.gen && c.parent != inst:
			// Claimed this build by another owner, so it is alive.
		case c.gen != rt.gen || c.parent != inst:
			rt.retireChild(c)
		}
	}
	rt.retire(oldRoot)
}

// retire forgets nodes of a replaced subtree. Subtrees of instances that
// were kept (and re-attached to the new tree) are skipped.
// An element with an Exit that really leaves is not forgotten: it becomes a
// ghost, drawn until its exit ends. Its subtree is forgotten with it.
// listenOutside registers n's OnClickOutside. Listeners are kept here rather
// than collected by paint, so one that is off screen still hears clicks. A
// rebuilt element replaces the entry of the node it replaces.
func (rt *Runtime) listenOutside(n *node) {
	for i, o := range rt.outside {
		if o.id == n.id {
			rt.outside[i] = n
			return
		}
	}
	rt.outside = append(rt.outside, n)
}

func (rt *Runtime) retire(n *node) { rt.retireNode(n, true) }

func (rt *Runtime) retireNode(n *node, mayExit bool) {
	if n == nil {
		return
	}
	if b := n.boundary; b != nil && b.root == n && !b.disposed && (b.rt != rt || b.gen == rt.gen && n.gen != rt.gen) {
		return // a reused instance's subtree, now part of the new tree, or one taken by another runtime
	}
	if n.reused() {
		// Rebuilt in place (see newNode): the node stays, and of the children it had
		// before, those that were not rebuilt in place are retired as usual.
		n.bits &^= nodeReused
		kids := n.oldKids
		for i, c := range kids {
			kids[i] = nil
			rt.retireNode(c, mayExit)
		}
		n.oldKids = kids[:0]
		return
	}
	if n.reuseGen == rt.gen && rt.byID[n.id] == n {
		return // rebuilt in place earlier in this build, and live: its old children are dealt with
	}
	leaving := rt.byID[n.id] == n
	if leaving {
		delete(rt.byID, n.id)
		delete(rt.layWatches, n.id)
		if n.st != nil {
			// What the element would have reported at its end will not come.
			n.st.enterDone.cancel()
			n.st.playDone.cancel()
		}
		if st := rt.states[n.id]; st != nil && st.gen != rt.gen {
			delete(rt.states, n.id)
		}
	}
	if leaving && n.flags&flagOutside != 0 {
		rt.outside = slices.DeleteFunc(rt.outside, func(o *node) bool { return o.id == n.id })
	}
	if leaving && rt.ctxMenu != nil && (rt.ctxMenu.id == n.id || rt.ctxMenu.host == n.id) {
		rt.closeContextMenu(false) // the element it is open on, or hung from, has gone
	}
	if leaving && n.div != nil && n.div.modal != nil {
		rt.modalClosed(n)
	}
	if leaving && n.flags&flagMatched != 0 {
		rt.departMatched(n) // its match, if one comes in this build, flies from where it was
	}
	// Only an element that was drawn in the last paint has something to fade
	// out; one that was off screen (culled) simply goes.
	exits := mayExit && leaving && n.div != nil && n.div.exit != nil && n.paintGen == rt.paintGen && !rt.sys.ReducedMotion
	// Held content is kept to be drawn by its box while the box shrinks (see
	// reflowSpec).
	held := !exits && mayExit && leaving && n.flags&flagHeld != 0 && rt.hold(n)
	if exits {
		n.st.leaveAt = rt.now()
		rt.ghosts = append(rt.ghosts, n)
	} else if mayExit && leaving && n.div != nil && n.div.exit != nil && n.div.exit.a.OnDone != nil {
		// Removed without its exit, the element has finished leaving at once.
		rt.done(rt.now(), func() func() { return n.div.exit.a.OnDone })
	}
	for _, c := range n.children {
		rt.retireNode(c, !exits && !held)
	}
	if p := n.textPaint; p != nil {
		// The node is gone, unless it is drawn as part of content that leaves or is
		// held; then its next paint makes another.
		n.textPaint = nil
		rt.recyclePaintedText(p)
	}
}

func (rt *Runtime) disposeInstance(inst *componentInstance) {
	if inst.disposed {
		return
	}
	inst.disposed = true
	inst.unsubscribe()
	// Cleared before they run, so that each runs once and no closure outlives the instance.
	disposers := inst.disposers
	inst.disposers = nil
	for _, fn := range disposers {
		fn()
	}
	inst.releaseQueries()
	if rt.instances[inst.id] == inst {
		delete(rt.instances, inst.id)
		delete(rt.states, inst.id)
	}
	if r := inst.retain; r != nil && r.hub.live[r.key] == inst {
		delete(r.hub.live, r.key)
	}
	if inst.parked {
		// Parked nodes are in no build any more, so nothing else forgets their states.
		forNodes(inst.root, func(n *node) { delete(rt.states, n.id) })
	}
	for _, c := range inst.children {
		if c.parent == inst { // a retained child that another owner claimed is not disposed (see retain.go)
			rt.disposeInstance(c)
		}
	}
}

// newNode returns the node for an element built under parent. An element that is
// rebuilt where it was, with the same kind and the same parent, gets its node back
// rather than a new one: the node stays the same object across builds, so that the
// nodes of a list or a tree are not allocated again on each build. Its children
// before this build are kept in oldKids, which retire deals with (see retireNode),
// and the node is marked reused until then. A node is not reused twice in one build.
func (rt *Runtime) newNode(kind nodeKind, id uint64, parent *node, owner *componentInstance) *node {
	var n *node
	if old := rt.byID[id]; old != nil && old.kind == kind && old.rt == rt && old.gen != rt.gen &&
		old.parent == parent && len(old.oldKids) == 0 && old != rt.noReuse {
		// The arrays of the children and of the layout children are kept for this
		// build's children, cleared of the old pointers.
		prev, spare, lc, pa := old.children, old.oldKids[:0], old.lay.Children[:0], old.painted[:0]
		clear(lc[:cap(lc)])
		clear(pa[:cap(pa)])
		tp := old.textPaint // checked against each paint, so it stays (see paintedText)
		*old = node{rt: rt, kind: kind, id: id, parent: parent, owner: owner, gen: rt.gen}
		old.oldKids, old.children, old.lay.Children, old.painted = prev, spare, lc, pa
		old.textPaint = tp
		old.bits |= nodeReused
		old.reuseGen = rt.gen
		rt.nodesReused++
		n = old
	} else {
		n = &node{rt: rt, kind: kind, id: id, parent: parent, owner: owner, gen: rt.gen}
		if rt.byID[id] == nil { // a new element, not a rebuild of an existing one
			n.bits |= nodeFresh
		}
	}
	if rt.insp != nil {
		delete(rt.insp.edits, id) // a live edit lasts until its element is built again
	}
	if n.fresh() {
		rt.dropGhost(id)
	}
	rt.byID[id] = n
	rt.stats.NodesBuilt++
	return n
}

// instance claims (creating if needed) the instance for a component or
// composite element, rendering it if it is new, dirty or was given a new
// element by its re-rendered parent. Otherwise its subtree is reused.
func (rt *Runtime) instance(id uint64, el Element, owner *componentInstance, parent *node, inh textStyle) *componentInstance {
	inst := rt.instances[id]
	if inst == nil || inst.disposed {
		var slot *retainSlot
		if c, ok := el.(*ComponentElement); ok {
			slot = c.retain
		}
		if slot != nil {
			inst = slot.hub.claim(rt, slot.key, parent)
		}
		if inst == nil {
			inst = &componentInstance{rt: rt, id: id}
			inst.dirty.Store(true)
			rt.instances[id] = inst
			if slot != nil {
				slot.hub.live[slot.key] = inst
				inst.retain = slot
			}
		}
	}
	inst.gen = rt.gen
	inst.parent = owner
	inst.depth = 0
	if owner != nil {
		inst.depth = owner.depth + 1
		owner.children = append(owner.children, inst)
	}
	if inst.parentNode != parent {
		inst.reparent(parent)
	}
	if inst.el != el {
		inst.el = el
		inst.dirty.Store(true)
	}
	if inst.dirty.Load() {
		inst.inh = inh
		rt.renderInstance(inst)
		return inst
	}
	// Reuse: re-attach the retained subtree and pass down inherited text
	// style if it changed.
	inst.root.parent = parent
	inst.keepOutput(rt.gen)
	if inst.inh != inh {
		rt.applyInherited(inst.root, inh)
	}
	inst.inh = inh
	return inst
}

func (rt *Runtime) buildNode(el Element, parent *node, id uint64, depth int, inh textStyle, owner *componentInstance) *node {
	n := rt.buildNodeKind(el, parent, id, depth, inh, owner)
	if n == nil {
		return nil
	}
	rt.finishNode(n, el, parent)
	return n
}

// finishNode gives a built node its key and its layout motion. It is not
// inlined (see buildDiv).
//
//go:noinline
func (rt *Runtime) finishNode(n *node, el Element, parent *node) {
	if n.key == "" {
		// The output of a keyed component or field answers to its key.
		if k, ok := el.(keyed); ok {
			n.key = k.elementKey()
		}
	}
	if n.style.LayoutSpring.Duration > 0 || n.flags&flagLayoutSpring != 0 ||
		parent != nil && parent.div != nil && parent.div.kidsSpring.Duration > 0 {
		rt.setLayoutSpring(n, parent)
	}
	if n.flags&flagMatched != 0 {
		rt.setMatched(n)
	}
}

// uniqueChildID returns the identity of the child c at index i of the node id,
// made unique when another element of this build already has it (see
// duplicateKey). It is not inlined (see buildDiv).
//
//go:noinline
func (rt *Runtime) uniqueChildID(id uint64, i int, c Element) uint64 {
	cid := childID(id, i, c)
	if rt.claimed(cid) {
		cid = rt.duplicateKey(cid, c)
	}
	return cid
}

// overlayChildren returns the tooltip and the context menu of the div id, or nil
// for each that does not show. It is not inlined (see buildDiv): the context
// menu's element is large.
//
//go:noinline
func (rt *Runtime) overlayChildren(e *DivElement, id uint64) (tip, menu Element) {
	if e.tooltip != "" && rt.tipShown == id {
		tip = rt.tooltipElement(e.tooltip)
	}
	if rt.ctxMenu != nil && rt.ctxMenu.host == id {
		menu = contextMenuAt(rt, rt.ctxMenu)
	}
	return tip, menu
}

func (rt *Runtime) buildNodeKind(el Element, parent *node, id uint64, depth int, inh textStyle, owner *componentInstance) *node {
	if depth > 256 {
		panic("ui: element tree is deeper than 256 levels; a component probably renders itself recursively")
	}
	switch e := el.(type) {
	case nil:
		return nil
	case *ComponentElement:
		if e == nil {
			return nil
		}
		return rt.instance(id, e, owner, parent, inh).root
	case expander:
		return rt.instance(id, e, owner, parent, inh).root
	case Renderer:
		return rt.instance(id, e, owner, parent, inh).root
	case *DivElement:
		if e == nil {
			return nil
		}
		n := rt.buildDiv(e, id, parent, owner, inh)
		if k := len(e.children); k > 0 {
			// The children are known, so their lists are made once rather than grown.
			n.children = make([]*node, 0, k)
			n.lay.Children = make([]*layout.Node, 0, k)
		}
		for i, c := range e.children {
			cn := rt.buildNode(c, n, rt.uniqueChildID(id, i, c), depth+1, n.ts, owner)
			if cn == nil {
				continue
			}
			n.children = append(n.children, cn)
			n.lay.Children = append(n.lay.Children, &cn.lay)
		}
		// The div's tooltip and context menu, while they show, follow its children.
		tip, menu := rt.overlayChildren(e, id)
		for _, c := range [2]Element{tip, menu} {
			if c == nil {
				continue
			}
			if cn := rt.buildNode(c, n, rt.uniqueChildID(id, len(e.children), c), depth+1, n.ts, owner); cn != nil {
				n.children = append(n.children, cn)
				n.lay.Children = append(n.lay.Children, &cn.lay)
			}
		}
		rt.reorder(n)
		return n
	case *editorElement:
		return rt.buildEditorNode(e, id, parent, owner, inh)
	case *TextElement:
		return rt.buildText(e, id, parent, owner, inh)
	case *IconElement:
		return rt.buildIcon(e, id, parent, owner)
	case *ImageElement:
		return rt.buildImage(e, id, parent, owner)
	}
	panic(fmt.Sprintf("ui: unsupported element type %T; build elements with ui constructors such as ui.Div, ui.Text or ui.Component", el))
}

// buildDiv builds the node of a div, without its children: its flags, focus,
// style and motion state. buildNodeKind then builds the children, recursively.
//
// It is not inlined, and neither are the builders of the other leaf kinds, so
// that buildNodeKind, which runs once for each level of the tree, keeps few
// locals. Safari gives each local of a WebAssembly function its own stack slot,
// and ran out of stack on deep pages when this code was part of every level.
//
//go:noinline
func (rt *Runtime) buildDiv(e *DivElement, id uint64, parent *node, owner *componentInstance, inh textStyle) *node {
	// Held content (see reflowSpec) that the last paint drew and this build
	// hides is kept as it was, to be drawn while its box shrinks: its node
	// is not rebuilt in place.
	var shown, hidden *node
	if e.reflow != nil && e.reflow.held {
		if old := rt.byID[id]; old != nil && old.gen != rt.gen {
			shown = old
			if e.noDisplay && old.flags&flagNoDisplay == 0 {
				hidden = old
				rt.noReuse = old
			}
		}
	}
	n := rt.newNode(kindDiv, id, parent, owner)
	rt.noReuse = nil
	n.div = e
	if e.revealRow {
		rt.revealRows = append(rt.revealRows, n)
	}
	if e.overlay != 0 {
		n.flags |= flagOverlay
	}
	if e.h.onClickOutside != nil {
		n.flags |= flagOutside
		rt.listenOutside(n)
	}
	if e.vlist != nil || e.vrows != nil {
		n.flags |= flagList
	}
	if e.exit != nil {
		n.flags |= flagExit
	}
	if e.dragSpec != nil {
		n.flags |= flagDrag
	}
	if len(e.drops) > 0 {
		n.flags |= flagDrop
	}
	if e.noDisplay {
		n.flags |= flagNoDisplay
	}
	if e.reflow != nil {
		if e.reflow.spring.Duration > 0 {
			n.flags |= flagLayoutSpring // confirmed by setLayoutSpring
		}
		if e.reflow.matched != "" {
			n.flags |= flagMatched
		}
		if e.reflow.held {
			n.flags |= flagHeld
			rt.setHeld(n, !e.noDisplay, !e.noDisplay && (n.fresh() || shown != nil && shown.flags&flagNoDisplay != 0))
			if hidden != nil {
				rt.hold(hidden)
			}
		}
	}
	if e.watchesLayout() {
		if rt.layWatches == nil {
			rt.layWatches = map[uint64]*node{}
		}
		rt.layWatches[n.id] = n
	} else if rt.layWatches != nil {
		delete(rt.layWatches, n.id)
	}
	rt.attachFocus(n)
	n.style = rt.resolveStyle(n)
	n.lay.Style = n.style.layoutStyle(1)
	if e.overlay != 0 {
		n.lay.Style.Position = layout.Floating
	}
	n.lay.Style.MatchParentWidth = e.matchAnchor
	n.lay.Style.Hidden = e.noDisplay
	n.ts = coverInherit(n, inh).inherit(&n.style)
	if e.hover != nil || e.pressed != nil || e.focused != nil || e.focusWithin != nil || n.style.Transition > 0 ||
		n.style.OverflowX == OverflowScroll || n.style.OverflowY == OverflowScroll || e.enter != nil || e.exit != nil ||
		n.style.Spring.Duration > 0 || e.play != nil || e.selects == selectsAcross {
		n.st = rt.state(id)
		if n.fresh() {
			// A new element forgets any exit its ID had, and enters now, or
			// later when it is staggered.
			n.st.leaveAt, n.st.enterAt = time.Time{}, time.Time{}
			n.st.enterDone.cancel()
			n.st.enterDone = nil
			if e.enter != nil {
				n.st.enterAt = rt.now().Add(rt.staggered(parent, e.enter.a.Stagger))
				if a := &e.enter.a; a.OnDone != nil {
					n.st.enterDone = rt.done(n.st.enterAt.Add(max(a.Delay, 0)+a.Duration), func() func() {
						if n := rt.byID[id]; n != nil && n.div != nil && n.div.enter != nil {
							return n.div.enter.a.OnDone
						}
						return nil
					})
				}
			}
		}
		// Keyframes play from the start when the element appears and when
		// their key changes.
		if e.play == nil {
			n.st.playAt = time.Time{}
			n.st.playDone.cancel()
		} else if n.fresh() || n.st.playAt.IsZero() || n.st.playKey != e.play.key {
			n.st.playAt, n.st.playKey = rt.now(), e.play.key
			n.st.playDone.cancel()
			n.st.playDone = nil
			if a := &e.play.a; a.OnDone != nil && !a.Repeat {
				n.st.playDone = rt.done(n.st.playAt.Add(max(a.Delay, 0)+a.Duration), func() func() {
					if n := rt.byID[id]; n != nil && n.div != nil && n.div.play != nil {
						return n.div.play.a.OnDone
					}
					return nil
				})
			}
		}
	}
	rt.setOverhang(n)
	return n
}

// buildEditorNode builds the node of a code editor. // It is not inlined; see buildDiv.
//
//go:noinline
func (rt *Runtime) buildEditorNode(e *editorElement, id uint64, parent *node, owner *componentInstance, inh textStyle) *node {
	n := rt.newNode(kindEditor, id, parent, owner)
	rt.buildEditor(e, n, inh)
	rt.attachFocus(n)
	return n
}

// buildText builds the node of a text element. // It is not inlined; see buildDiv.
//
//go:noinline
func (rt *Runtime) buildText(e *TextElement, id uint64, parent *node, owner *componentInstance, inh textStyle) *node {
	n := rt.newNode(kindText, id, parent, owner)
	n.textEl = e
	n.style = e.style
	n.ts = inh.inherit(&e.style)
	if e.isRich() {
		n.rich = buildRich(e)
		if n.rich.interactive {
			n.flags |= flagRich
		}
	}
	n.lay.Style = e.style.layoutStyle(1)
	n.lay.Measure = n
	if e.selectable {
		if n.style.Cursor == CursorDefault {
			n.style.Cursor = CursorText
		}
		rt.buildSelectable(n)
	}
	rt.setOverhang(n)
	return n
}

// buildIcon builds the node of an icon. // It is not inlined; see buildDiv.
//
//go:noinline
func (rt *Runtime) buildIcon(e *IconElement, id uint64, parent *node, owner *componentInstance) *node {
	n := rt.newNode(kindIcon, id, parent, owner)
	n.icon = e
	n.style = e.style
	n.lay.Style = e.style.layoutStyle(0)
	n.lay.Measure = n
	rt.setOverhang(n)
	return n
}

// buildImage builds the node of an image. // It is not inlined; see buildDiv.
//
//go:noinline
func (rt *Runtime) buildImage(e *ImageElement, id uint64, parent *node, owner *componentInstance) *node {
	n := rt.newNode(kindImage, id, parent, owner)
	n.img = e
	n.style = e.style
	n.lay.Style = e.style.layoutStyle(1)
	n.lay.Measure = n
	rt.setOverhang(n)
	return n
}

// attachFocus connects a focus handle to its element and applies AutoFocus
// to elements that just appeared.
func (rt *Runtime) attachFocus(n *node) {
	d := n.div
	if d == nil {
		return
	}
	if h := d.handle; h != nil {
		h.rt, h.id = rt, n.id
		if len(h.readers) > 0 {
			// A component that read the handle's focus before its element was built.
			h.list()
			h.recheck()
		}
		if h.pending && !slices.Contains(rt.pendingHandles, h) {
			rt.pendingHandles = append(rt.pendingHandles, h)
		}
	}
	if d.autoFocus && n.fresh() {
		rt.pendingFocus = n.id
	}
	if d.modal != nil && n.fresh() {
		rt.modalMounted(n)
	}
}

// duplicateKey reports two siblings sharing a key and gives the later one a
// distinct identity, so state is never shared between them.
func (rt *Runtime) duplicateKey(id uint64, e Element) uint64 {
	key := ""
	if k, ok := e.(keyed); ok {
		key = k.elementKey()
	}
	if rt.warn != nil {
		rt.warn(fmt.Sprintf("duplicate key %q among siblings; keys must be unique within a parent, "+
			"otherwise hover, focus and scroll state can attach to the wrong element. "+
			"Derive keys from a unique field such as an ID.", key))
	}
	for i := uint64(1); ; i++ {
		alt := mix(id, i)
		if !rt.claimed(alt) {
			return alt
		}
	}
}

// reorder rebuilds a node's paint order (children sorted by ZIndex).
//
// It is not inlined (see buildDiv).
//
//go:noinline
func (rt *Runtime) reorder(n *node) {
	hasZ := false
	for _, c := range n.children {
		hasZ = hasZ || c.style.ZIndex != 0
	}
	if !hasZ && len(rt.raised) == 0 {
		// Without a ZIndex or a raised dialog the paint order is the children's
		// order, so the two share the slice. Nothing writes to order in place
		// unless raised is set (see raiseDialogs), so the copy below is kept for it.
		n.order = n.children
		return
	}
	n.order = append([]*node(nil), n.children...)
	if hasZ {
		sort.SliceStable(n.order, func(a, b int) bool { return n.order[a].style.ZIndex < n.order[b].style.ZIndex })
	}
	rt.raiseDialogs(n)
}

// resolveStyle merges a div's hover/pressed/focused styles for its current state.
func (rt *Runtime) resolveStyle(n *node) Style {
	e := n.div
	s := e.style
	if e.hover != nil && rt.isHovered(n.id) {
		s = s.Merge(rt.inState(*e.hover, "hover"))
	}
	if e.pressed != nil && rt.isPressed(n.id) {
		s = s.Merge(rt.inState(*e.pressed, "pressed"))
	}
	if e.focused != nil && rt.focusID == n.id {
		s = s.Merge(rt.inState(*e.focused, "focus"))
	}
	if e.focusVisible != nil && rt.focusID == n.id && rt.keyboardModality {
		s = s.Merge(rt.inState(*e.focusVisible, "focus visible"))
	}
	if e.defaultFocusRing() && rt.focusID == n.id && rt.keyboardModality && s.Clear&ClearShadows == 0 {
		// The ring keeps the element's own shadows, and is drawn after them. ClearShadows
		// removes it too.
		s.Shadows = append(slices.Clip(s.Shadows), Shadow{Spread: 2, Color: rt.theme.FocusRing})
	}
	if e.focusWithin != nil && rt.focusInside(n.id) {
		s = s.Merge(rt.inState(*e.focusWithin, "focus within"))
	}
	if rt.drag.active {
		if e.dragging != nil && rt.drag.source == n.id {
			s = s.Merge(rt.inState(*e.dragging, "drag"))
		}
		if rt.drag.targetSpec != nil && rt.drag.target == n.id {
			if over := rt.drag.targetSpec.overStyle(); over != nil {
				s = s.Merge(rt.inState(*over, "drop target"))
			}
		}
	}
	if edit, ok := rt.liveEdit(n.id); ok {
		s = s.Merge(edit) // the inspector's edit is the last layer (see inspect.go)
	}
	return s
}

// focusInside reports whether the focused element is id or a descendant.
func (rt *Runtime) focusInside(id uint64) bool {
	for f := rt.byID[rt.focusID]; f != nil; f = f.parent {
		if f.id == id {
			return true
		}
	}
	return false
}

// glyphOverhang is how far text and icons may draw past their boxes: glyph
// overshoot and subpixel antialiasing.
const glyphOverhang = 2

// inkOverhang returns how far a node's drawing can reach beyond its box on
// each side, and how far it is scaled up beyond 1, from its style, its
// entrance and exit motions and its keyframes. Offsets and motion slides move the drawing, so
// they add to the reach. The values bound what paint draws, which is what
// culling relies on.
func inkOverhang(s *Style, enter, exit *motionSpec, play *playSpec) (over, grow float32) {
	for _, sh := range s.Shadows {
		// A blur of sigma Blur/2 is drawn out to about four sigmas.
		reach := max(abs32(sh.X), abs32(sh.Y)) + 2*sh.Blur + max(sh.Spread, 0)
		over = max(over, reach)
	}
	over += abs32(s.OffsetX) + abs32(s.OffsetY)
	grow = growth(s.Scale)
	for _, sp := range [2]*motionSpec{enter, exit} {
		if sp == nil {
			continue
		}
		over += abs32(sp.m.x) + abs32(sp.m.y)
		grow = max(grow, growth(sp.m.scale))
	}
	if play != nil {
		// Keyframes reach no further than their farthest stop.
		var reach float32
		for _, f := range play.frames {
			reach = max(reach, abs32(f.Motion.x)+abs32(f.Motion.y))
			grow = max(grow, growth(f.Motion.scale))
		}
		over += reach
	}
	return over, grow
}

// growth is how far a scale s (0 = unset) can draw beyond the element's box.
// A scale below 1 counts as much as the same scale above it: a spring, or an
// easing such as ease.Spring, that settles from it to 1 overshoots by up to as
// much on the other side.
func growth(s float32) float32 {
	if s == 0 {
		return 0
	}
	return abs32(s - 1)
}

// setOverhang sets n's ink overhang from its style and motions and reports
// whether it changed. An element with a Transition or a Spring keeps the
// largest value it has had, since its displayed offset and scale ease from the
// old target. A spring overshoots by less than its Bounce, so its values are
// widened by that much.
func (rt *Runtime) setOverhang(n *node) bool {
	var enter, exit *motionSpec
	var play *playSpec
	if n.div != nil {
		enter, exit, play = n.div.enter, n.div.exit, n.div.play
	}
	over, grow := inkOverhang(&n.style, enter, exit, play)
	if n.kind == kindText || n.kind == kindIcon {
		over += glyphOverhang
	}
	if n.st != nil && (n.style.Transition > 0 || n.style.Spring.Duration > 0) {
		over, grow = max(over, n.st.overhang), max(grow, n.st.growOverhang)
		n.st.overhang, n.st.growOverhang = over, grow
		if n.style.Spring.Duration > 0 {
			k := 1 + n.style.Spring.bounce()
			over, grow = over*k, grow*k
		}
	}
	if over == n.lay.Overhang && grow == n.lay.GrowOverhang {
		return false
	}
	n.lay.Overhang, n.lay.GrowOverhang = over, grow
	return true
}

// restyle re-resolves one node's style after an interaction state change,
// without re-rendering anything. Layout is invalidated only if the new
// style affects layout.
func (rt *Runtime) restyle(id uint64) {
	n := rt.byID[id]
	if n == nil || n.div == nil {
		return
	}
	d := n.div
	if d.hover == nil && d.pressed == nil && d.focused == nil && d.focusWithin == nil && d.focusVisible == nil &&
		!d.defaultFocusRing() && d.dragging == nil && len(d.drops) == 0 && !rt.hasLiveEdit(id) {
		return
	}
	rt.restyleNode(n)
}

// restyleNode resolves the style of the div n again, with its state and its live
// edit, and lays it out again if the layout style changed.
func (rt *Runtime) restyleNode(n *node) {
	d := n.div
	s := rt.resolveStyle(n)
	n.style = s
	rt.restyled++
	rt.needPaint = true
	ls := s.layoutStyle(1)
	if d.overlay != 0 {
		ls.Position = layout.Floating
	}
	ls.MatchParentWidth = d.matchAnchor
	ls.Hidden = d.noDisplay
	if !ls.Equal(n.lay.Style) {
		n.lay.Style = ls
		rt.invalidateLayout(n)
	}
	// A hover can add a shadow or an offset, which changes what the node draws
	// beyond its box, so its ink is recomputed.
	if rt.setOverhang(n) {
		rt.invalidateLayout(n)
	}
	inh := rt.rootTextStyle()
	if n.parent != nil {
		inh = n.parent.ts
	}
	rt.applyInherited(n, inh)
	rt.requestFrame()
}

// applyInherited updates inherited text style below n, invalidating layout
// of text whose font changed. It stops where nothing changes.
func (rt *Runtime) applyInherited(n *node, inh textStyle) {
	ts := coverInherit(n, inh).inherit(&n.style)
	if ts == n.ts {
		return
	}
	n.ts = ts
	if n.kind == kindText {
		rt.invalidateLayout(n)
	}
	for _, c := range n.children {
		rt.applyInherited(c, ts)
	}
}

// coverInherit returns the text style that n inherits, given its parent's, inh. A
// dialog's cover inherits the root's, as if it were declared in the root, since
// it covers the window rather than the element it is declared in.
func coverInherit(n *node, inh textStyle) textStyle {
	if !n.covers() || n.parent == nil {
		return inh
	}
	top := n.parent
	for top.parent != nil {
		top = top.parent
	}
	return top.ts
}

// invalidateLayout marks n and its ancestors for re-layout.
func (rt *Runtime) invalidateLayout(n *node) {
	for ; n != nil; n = n.parent {
		n.lay.Invalidate()
	}
	rt.needLayout = true
}

func contains(ids []uint64, id uint64) bool {
	return slices.Contains(ids, id)
}

func (rt *Runtime) isHovered(id uint64) bool { return contains(rt.hoverIDs, id) }
func (rt *Runtime) isPressed(id uint64) bool { return contains(rt.pressIDs, id) }

// reportLayout calls the OnGridColumns of each grid whose column count has
// changed since it was last reported, and the OnResize of each element whose
// content size has. It runs after layout, whether or not the element is drawn,
// since an empty grid has no height to be drawn in. What the functions change
// is built and laid out before the frame is painted (see layoutChanged).
func (rt *Runtime) reportLayout() {
	for id, n := range rt.layWatches {
		if rt.byID[id] != n || n.div == nil || n.flags&flagNoDisplay != 0 {
			continue
		}
		st := rt.state(id)
		if fn := n.div.onGridCols(); fn != nil {
			if cols := n.lay.GridColumns(); cols > 0 && cols != st.gridCols {
				st.gridCols = cols
				fn(cols)
				rt.watchFired = true
			}
		}
		if fn := n.div.onResize(); fn != nil {
			s := &n.style
			be := s.borderEdges()
			w := max(n.lay.W-be.Left-be.Right-s.Padding.Left-s.Padding.Right, 0)
			h := max(n.lay.H-be.Top-be.Bottom-s.Padding.Top-s.Padding.Bottom, 0)
			if !st.sized || st.size != [2]float32{w, h} {
				st.size, st.sized = [2]float32{w, h}, true
				fn(w, h)
				rt.watchFired = true
			}
		}
	}
}

// layoutChanged reports whether the last layout resized a split or a title bar
// (see layoutWatchesResized) or called an OnGridColumns or OnResize.
func (rt *Runtime) layoutChanged() bool {
	resized := rt.layoutWatchesResized()
	fired := rt.takeWatchFired()
	return resized || fired
}

// takeWatchFired reports whether an OnGridColumns or OnResize was called since
// it was last asked, and clears it.
func (rt *Runtime) takeWatchFired() bool {
	f := rt.watchFired
	rt.watchFired = false
	return f
}
