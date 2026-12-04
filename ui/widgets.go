package ui

import (
	"image"
	"slices"

	"github.com/tyler-builds/jamb/access"
	"github.com/tyler-builds/jamb/icons"
	"github.com/tyler-builds/jamb/input"
)

// ButtonVariant selects a button's look.
type ButtonVariant uint8

const (
	// ButtonPrimary is the look for the main action of a form or a dialog.
	ButtonPrimary ButtonVariant = iota
	// ButtonSecondary is the default look, for an action that is not the main one.
	ButtonSecondary
	// ButtonGhost is a button with no fill or border, for an action of low emphasis.
	ButtonGhost
	// ButtonDanger is the look for an action that deletes or cannot be undone.
	ButtonDanger
)

// ButtonStyle is the look of each part of a button. A part's style merges over
// the built-in defaults of its variant, then over the theme's Button, then over
// the theme's Buttons for that variant, then over the Styles of the instance;
// see docs/styling.md. The states are parts of their own: RootHover while the
// pointer is over an enabled button, RootPressed while it is pressed,
// RootDisabled when it is disabled, RootLoading while it is loading (see
// ButtonElement.Loading), and RootFocusVisible while it has keyboard focus (its
// focus ring is added to the shadows of Root).
type ButtonStyle struct {
	Root             Style // the button: its size, shape, fill, border, font and text color
	RootHover        Style // the button while the pointer is over it, if enabled
	RootPressed      Style // the button while it is pressed
	RootDisabled     Style // the button when it is disabled
	RootLoading      Style // the button while it is loading
	RootFocusVisible Style // the button while it has keyboard focus
	Label            Style // the text of the label
	Icon             Style // the icon
}

// ButtonVariants holds the style of each variant of a button, for the theme's
// Buttons. It merges over Theme.Button, which applies to every variant.
type ButtonVariants struct {
	// Primary is the style of a ButtonPrimary button.
	Primary ButtonStyle
	// Secondary is the style of a ButtonSecondary button.
	Secondary ButtonStyle
	// Ghost is the style of a ButtonGhost button.
	Ghost ButtonStyle
	// Danger is the style of a ButtonDanger button.
	Danger ButtonStyle
}

// of returns the style of variant v.
func (bv *ButtonVariants) of(v ButtonVariant) *ButtonStyle {
	switch v {
	case ButtonSecondary:
		return &bv.Secondary
	case ButtonGhost:
		return &bv.Ghost
	case ButtonDanger:
		return &bv.Danger
	}
	return &bv.Primary
}

// controlSize is the size of a control: the default, Small or Large. The
// controls that have Small and Large share these sizes, so they line up in a row.
type controlSize uint8

const (
	sizeDefault controlSize = iota
	sizeSmall
	sizeLarge
)

// field returns a field's height, horizontal padding and text size at s, at the
// Text size of 100 percent.
func (s controlSize) field() (h, padX, fontSize float32) {
	switch s {
	case sizeSmall:
		return 28, 8, 13
	case sizeLarge:
		return 40, 12, 16
	}
	return 34, 10, 14
}

// buttonIconSize is the size of a button's icon at size s.
func buttonIconSize(s controlSize) float32 {
	switch s {
	case sizeSmall:
		return 14
	case sizeLarge:
		return 18
	}
	return 16
}

// buttonDefaults sets d to the built-in look of a button of variant v, from the
// colors of t. size is its size, iconOnly a button with no label, and
// disabled the state the disabled style is chosen for. Under high contrast a
// disabled button is GrayText and not dimmed.
func buttonDefaults(d *ButtonStyle, t *Theme, v ButtonVariant, size controlSize, iconOnly bool) {
	h, _, fs := size.field()
	px := float32(14)
	switch size {
	case sizeSmall:
		px = 10
	case sizeLarge:
		px = 18
	}
	if iconOnly {
		px = (h - buttonIconSize(size)) / 2
	}
	*d = ButtonStyle{
		Root: Style{Direction: Row, Align: Center, Justify: Center, Gap: 7, MinHeight: Px(h),
			Padding: XY(px, 0), Radius: t.Radius, FontSize: fs, FontWeight: FontMedium,
			Transition: t.Motion.hover(), Spring: t.Motion.Spring, NoShrink: true, fitWidth: true},
		RootDisabled: Style{Opacity: 0.5},
		RootLoading:  Style{Opacity: 0.8},
	}
	switch v {
	case ButtonPrimary:
		d.Root.Background, d.Root.TextColor, d.Root.Shadows = t.Accent, t.AccentText, []Shadow{ShadowSm}
		d.RootHover = Style{Background: t.AccentHover}
		d.RootPressed = Style{Background: t.AccentActive}
	case ButtonSecondary:
		d.Root.Background, d.Root.BorderWidth, d.Root.BorderColor = t.Surface, 1, t.BorderStrong
		d.Root.TextColor, d.Root.Shadows = t.Text, []Shadow{ShadowSm}
		d.RootHover = Style{Background: t.SurfaceHover, BorderColor: t.TextMuted}
		d.RootPressed = Style{Background: t.SurfaceActive}
	case ButtonGhost:
		d.Root.TextColor = t.TextMuted
		d.RootHover = Style{Background: t.SurfaceHover, TextColor: t.Text}
		d.RootPressed = Style{Background: t.SurfaceActive}
	case ButtonDanger:
		label := Hex("#ffffff")
		if t.HighContrast {
			label = t.Background // the Danger fill is the window's text color there
		}
		d.Root.Background, d.Root.TextColor, d.Root.Shadows = t.Danger, label, []Shadow{ShadowSm}
		d.RootHover = Style{Background: t.Danger.Lighten(0.08)}
		d.RootPressed = Style{Background: t.Danger.Darken(0.1)}
	}
	if t.HighContrast {
		// High contrast draws a disabled button in GrayText, not dimmed, and a loading
		// one in its own colors: the ring says that it is busy.
		d.RootDisabled = Style{Background: t.Surface, TextColor: t.Disabled, BorderWidth: 1, BorderColor: t.Disabled}
		d.RootLoading = Style{}
	}
}

// resolveButton sets st to the look of a button: the defaults of its variant,
// merged with the theme's Button, the theme's Buttons for the variant, and then
// the instance's Styles. Under high contrast the overrides are plain.
func resolveButton(ctx *Context, v ButtonVariant, size controlSize, iconOnly bool, inst, st *ButtonStyle) {
	t := ctx.Theme()
	buttonDefaults(st, t, v, size, iconOnly)
	st.layered(ctx,
		themeLayer(&t.Button), themeLayer(t.Buttons.of(v)), instanceLayer(inst))
}

// ButtonElement is a themed, clickable button.
type ButtonElement struct {
	label    string
	icon     *icons.Icon
	iconEnd  bool // the icon follows the label (see IconEnd)
	variant  ButtonVariant
	ctlSize  controlSize // see Small and Large
	disabled bool
	loading  bool // see Loading
	onClick  func()
	tooltip  string
	styles   ButtonStyle
	key      string
	name     string // the accessible name, see Label
	toggle   bool   // a toggle button, see AccessChecked
	checked  bool
	inert    bool         // set by DropdownMenu: the wrapper is exposed instead (see accessRole)
	noFocus  bool         // set by Tabs on its scroll buttons, which take no focus, as TabView's do
	handle   *FocusHandle // see FocusHandle; Modal.Default sets one if there is none
	size     sizing
	matched  string // see Matched
}

// Button creates a button with a text label. The default variant is Primary.
func Button(label string) *ButtonElement { return &ButtonElement{label: label} }

// IconButton creates a square, label-less Ghost button.
func IconButton(ic *icons.Icon) *ButtonElement {
	return &ButtonElement{icon: ic, variant: ButtonGhost}
}

func (*ButtonElement) isElement()           {}
func (b *ButtonElement) elementKey() string { return b.key }

// Key identifies the button among its siblings (see DivElement.Key).
func (b *ButtonElement) Key(k string) *ButtonElement { b.key = k; return b }

// OnClick sets the function that runs when the button is clicked.
func (b *ButtonElement) OnClick(fn func()) *ButtonElement { b.onClick = fn; return b }

// Icon sets an icon drawn before the button's label.
func (b *ButtonElement) Icon(ic *icons.Icon) *ButtonElement { b.icon, b.iconEnd = ic, false; return b }

// IconEnd sets an icon drawn after the button's label, as in "See all →". It
// replaces an icon set with Icon. A loading button's ring takes its place.
func (b *ButtonElement) IconEnd(ic *icons.Icon) *ButtonElement {
	b.icon, b.iconEnd = ic, true
	return b
}

// Variant sets the button's look (see ButtonVariant).
func (b *ButtonElement) Variant(v ButtonVariant) *ButtonElement { b.variant = v; return b }

// Primary sets the button's look to ButtonPrimary.
func (b *ButtonElement) Primary() *ButtonElement { return b.Variant(ButtonPrimary) }

// Secondary sets the button's look to ButtonSecondary.
func (b *ButtonElement) Secondary() *ButtonElement { return b.Variant(ButtonSecondary) }

// Ghost sets the button's look to ButtonGhost.
func (b *ButtonElement) Ghost() *ButtonElement { return b.Variant(ButtonGhost) }

// Danger sets the button's look to ButtonDanger.
func (b *ButtonElement) Danger() *ButtonElement { return b.Variant(ButtonDanger) }

// Small makes the button use the small control size.
func (b *ButtonElement) Small() *ButtonElement { b.ctlSize = sizeSmall; return b }

// Large makes the button larger: 40 px high with 16 px text, for prominent or
// touch-friendly actions. Small and Large replace each other.
func (b *ButtonElement) Large() *ButtonElement { b.ctlSize = sizeLarge; return b }

// Disabled sets whether the button is disabled, so that it cannot be pressed.
func (b *ButtonElement) Disabled(d bool) *ButtonElement { b.disabled = d; return b }

// Loading shows a busy ring and makes the button inert: clicks, Enter, Space,
// UIA Invoke and a modal's Default do nothing. It keeps focus, its Tab stop and
// its width: the ring takes the icon's place, or sits over the label, which is
// hidden. Assistive technology hears the same name, with the status
// Strings.Loading and access.StateBusy (aria-busy through UI Automation's
// AriaProperties); announce the wait if it needs to be heard (see Announce).
// A uitest Click on it fails the test.
// Disabled(true) wins over Loading.
func (b *ButtonElement) Loading(on bool) *ButtonElement { b.loading = on; return b }

// The sizing methods give the button's outer box a size. A button is as wide as
// its label by default, and Width(Full) fills its container (see Sizing in
// docs/styling.md).
func (b *ButtonElement) Width(l Length) *ButtonElement { b.size.setWidth(l); return b }

// Height sets the height of the button.
func (b *ButtonElement) Height(l Length) *ButtonElement { b.size.setHeight(l); return b }

// MinWidth sets the smallest width of the button.
func (b *ButtonElement) MinWidth(l Length) *ButtonElement { b.size.setMinWidth(l); return b }

// MinHeight sets the smallest height of the button.
func (b *ButtonElement) MinHeight(l Length) *ButtonElement { b.size.setMinHeight(l); return b }

// MaxWidth sets the largest width of the button.
func (b *ButtonElement) MaxWidth(l Length) *ButtonElement { b.size.setMaxWidth(l); return b }

// MaxHeight sets the largest height of the button.
func (b *ButtonElement) MaxHeight(l Length) *ButtonElement { b.size.setMaxHeight(l); return b }

// Grow makes the button take a share of the free space on its parent's main axis.
func (b *ButtonElement) Grow(f float32) *ButtonElement { b.size.setGrow(f); return b }

// GridSpan sets how many columns and rows the button covers in its parent's grid.
func (b *ButtonElement) GridSpan(cols, rows int) *ButtonElement { b.size.setSpan(cols, rows); return b }

// Label names the button for assistive technology. A button with text needs
// no label, since its text is its name; an icon-only button does.
func (b *ButtonElement) Label(s string) *ButtonElement { b.name = s; return b }

// accessName is the name the button is exposed with: its Label, then its text,
// then its tooltip.
func (b *ButtonElement) accessName() string {
	switch {
	case b.name != "":
		return b.name
	case b.label != "":
		return b.label
	}
	return b.tooltip
}

// FocusHandle lets code focus the button (see NewFocusHandle). A modal's
// Default button keeps the handle it was given.
func (b *ButtonElement) FocusHandle(h *FocusHandle) *ButtonElement { b.handle = h; return b }

// AccessChecked makes the button a toggle button, such as a pin that is on or off.
// Assistive technology reports its state, and the button's click handler
// changes it. Give an icon-only toggle a Label that names what it toggles.
func (b *ButtonElement) AccessChecked(on bool) *ButtonElement {
	b.toggle, b.checked = true, on
	return b
}

// Tooltip shows s below the button after the pointer rests on it.
func (b *ButtonElement) Tooltip(s string) *ButtonElement { b.tooltip = s; return b }

// Style sets the look of the button's Root part, for this instance only. It is
// the same as Styles(ButtonStyle{Root: s}); calling it again merges.
func (b *ButtonElement) Style(s Style) *ButtonElement { return b.styleOf(&s) }

func (b *ButtonElement) styleOf(s *Style) *ButtonElement {
	b.styles.Root.mergeFrom(s, false)
	return b
}

// LayoutSpring moves the button to a new place in the layout as the spring s, as
// DivElement.LayoutSpring does. It is the same as Style(Style{LayoutSpring: s}).
func (b *ButtonElement) LayoutSpring(s Spring) *ButtonElement {
	return b.styleOf(&Style{LayoutSpring: s})
}

// Matched gives the button a shared-element id, as DivElement.Matched does:
// when a build removes a button with the id and adds another, the new one
// flies from where the old one was.
func (b *ButtonElement) Matched(id string) *ButtonElement { b.matched = id; return b }

// Styles sets the look of the parts of the button, for this instance only. Set
// fields win over the theme's Button and Buttons and the defaults of the
// variant; see ButtonStyle and docs/styling.md. Calling Styles again merges with
// the earlier values.
func (b *ButtonElement) Styles(st ButtonStyle) *ButtonElement { return b.stylesOf(&st) }

func (b *ButtonElement) stylesOf(st *ButtonStyle) *ButtonElement {
	b.styles.mergeFrom(st, false)
	return b
}

func (b *ButtonElement) expand(ctx *Context) Element {
	t := ctx.Theme()
	iconSize := buttonIconSize(b.ctlSize)
	var st ButtonStyle
	resolveButton(ctx, b.variant, b.ctlSize, b.label == "", &b.styles, &st)
	d := Div().asPart("Button.Root").styleOf(&st.Root)
	if b.matched != "" {
		d.Matched(b.matched)
	}
	busy := b.loading && !b.disabled
	if b.disabled {
		d.styleOf(&st.RootDisabled).Cursor(CursorNotAllowed)
		d.hover, d.pressed = nil, nil
	} else if busy {
		// A loading button keeps the focus it has and its Tab stop, so that the
		// focus is not lost while the work it started runs. Its click does nothing:
		// Enter and Space on it are taken, and do not go on to a modal's Default.
		d.styleOf(&st.RootLoading).OnClick(func() {}).Cursor(CursorDefault)
		if !b.noFocus {
			d.Focusable()
		}
		if b.handle != nil {
			d.FocusHandle(b.handle)
		}
	} else {
		d.hoverOf(&st.RootHover).pressedOf(&st.RootPressed)
		// Enabled buttons take part in Tab navigation and respond to Enter and
		// Space. The focus ring is a spread shadow, so it adds no layout shift.
		if !b.noFocus {
			d.Focusable()
		}
		if b.handle != nil {
			d.FocusHandle(b.handle)
		}
		if b.onClick != nil {
			d.OnClick(b.onClick)
		}
	}
	var ring Element
	if busy {
		ring = loadingRing(iconSize, st.Root.Merge(st.RootLoading).TextColor, t)
	}
	var ic *DivElement
	if b.icon != nil {
		ic = Div().asPart("Button.Icon").styleOf(&st.Icon)
		if ring != nil {
			ic.Child(ring) // the ring takes the icon's place, at its size
		} else {
			ic.Child(Icon(b.icon).Size(iconSize))
		}
		if !b.iconEnd {
			d.Child(ic)
		}
	}
	if b.label != "" {
		label := Div().asPart("Button.Label").styleOf(&st.Label).Child(Text(b.label).NoWrap())
		if ring != nil && b.icon == nil {
			// The label keeps its room, so the button keeps its width, and the ring
			// is drawn over it.
			label.Opacity(0)
			d.Child(label).Child(Div().Absolute().Left(0).Right(0).Top(0).Bottom(0).
				Row().Align(Center).Justify(Center).Child(ring))
		} else {
			d.Child(label)
		}
	}
	if ic != nil && b.iconEnd {
		d.Child(ic)
	}
	d.Tooltip(b.tooltip)
	a := d.access()
	a.role, a.name, a.disabled, a.inert = access.RoleButton, b.name, b.disabled, b.inert
	if busy {
		a.status, a.busy = ctx.Strings().Loading, true
	}
	if b.toggle {
		a.toggle, a.checked, a.checkedSet = true, b.checked, true
	}
	if !b.disabled && !b.noFocus {
		// The focus ring is added to the shadows of the button, so it is drawn
		// with the button's own shadow. RootFocusVisible can replace it.
		ring := Shadow{Spread: 2, Color: t.FocusRing}
		d.focusVisibleOf(ringStyle(st.Root.Shadows, ring, &st.RootFocusVisible))
	}
	return b.size.apply(d)
}

// loadingRing is the busy ring of a loading button, of the icon's size and in the
// button's text color c (the theme's text color when the button has none), which
// high contrast keeps, so the ring shows on any fill. It is hidden from assistive
// technology: the button's status says that it is loading.
func loadingRing(size float32, c Color, t *Theme) Element {
	if c.IsZero() {
		c = t.Text
	}
	r := ProgressRing().Size(size)
	r.color = c
	return Div().AccessHidden().Child(r)
}

// Divider is a 1px horizontal rule in the theme's border color.
func Divider() Element { return dividerElement{} }

type dividerElement struct{}

func (dividerElement) isElement() {}
func (dividerElement) expand(ctx *Context) Element {
	return Div().Height(Px(1)).Shrink(0).Background(ctx.Theme().Border)
}

// FieldStyle is the look of the text frame of a text field: TextInput, TextArea
// and NumberInput. A part's style merges over the built-in defaults, then over
// the theme's Field, then over the Styles of the instance. A NumberInput also
// takes its theme's and instance's NumberInput parts; see docs/styling.md.
//
// Frame is the box around the text. Its states are FrameHover, while the pointer
// is over an editable field, and FrameFocusWithin, while the focus is inside it.
// FrameDisabled is the frame of a disabled field, FrameReadOnly that of a
// read-only one (see TextInputElement.ReadOnly), and FrameInvalid that of a field
// whose value is not valid.
// Text is the text inside the frame, with its TextColor and font, and Selection
// is the background of the selected text. Placeholder is the text shown while a
// TextInput or TextArea is empty. Leading and Trailing are the containers of the
// content before and after the text: the icon (see Icon) and the element of
// Leading, and the element of Trailing. A number input has no placeholder, icon
// or element, so Placeholder, Leading and Trailing do not apply to it. Button is
// each button that a TextInput puts in its Trailing part (see Clearable and
// Revealable), and
// ButtonHover such a button while the pointer is over it; a TextArea has none. The
// caret is drawn in the text color, and its width and blink follow the system
// settings.
type FieldStyle struct {
	Frame            Style // the box around the text; not drawn when a field is Borderless
	FrameHover       Style // the frame while the pointer is over it, if the field is enabled (paint only)
	FrameFocusWithin Style // the frame while the focus is inside it (paint only)
	FrameDisabled    Style // the frame of a disabled field
	FrameReadOnly    Style // the frame of a read-only field
	FrameInvalid     Style // the frame of a field whose value is not valid
	Text             Style // the text inside the frame: TextColor and font
	Placeholder      Style // the placeholder, while the field is empty
	Selection        Style // the background of the selected text
	Leading          Style // the container of the icon and the Leading element, before the text
	Trailing         Style // the container of the Trailing element, after the text
	Button           Style // each button of a TextInput in the Trailing part: the clear and reveal buttons
	ButtonHover      Style // such a button while the pointer is over it (paint only)
}

// fieldLayout is the layout a text frame is built for: a multi-line editor, a
// compact one (Small), or a disabled field.
type fieldLayout struct {
	multiline, disabled bool
	size                controlSize
	width               Length // the frame's width by default (see textFieldWidth)
}

// textFieldWidth is the default width of a text field at the Text size of 100
// percent, like a text input's default size in CSS. A field is fixed at this width
// by default, so it does not stretch; Width(Full) stretches it. It scales with the
// Text size, as the number input's width does.
const textFieldWidth = 240

// fieldDefaults sets d to the built-in look of a text frame with layout lay, from
// the colors of t. Under high contrast a disabled frame is GrayText and not
// dimmed, and an invalid frame is drawn in the text color.
func fieldDefaults(d *FieldStyle, t *Theme, lay fieldLayout) {
	*d = FieldStyle{
		Frame: Style{Direction: Row, Align: Center, Gap: 8, Padding: XY(10, 0), MinHeight: Px(34),
			Width: lay.width, contentMin: true, Radius: t.Radius, Background: t.Surface, BorderWidth: 1, BorderColor: t.BorderStrong,
			Transition: t.Motion.hover(), Spring: t.Motion.Spring},
		FrameHover:       Style{BorderColor: t.TextMuted},
		FrameFocusWithin: Style{BorderColor: t.Accent},
		FrameInvalid:     Style{BorderWidth: 2, BorderColor: t.Danger},
		Text:             Style{TextColor: t.Text},
		Placeholder:      Style{TextColor: t.TextSubtle},
		Selection:        Style{Background: t.Accent.Alpha(0.32)},
		Leading:          Style{Direction: Row, Align: Center, NoShrink: true, TextColor: t.TextSubtle},
		Trailing:         Style{Direction: Row, Align: Center, Gap: 2, NoShrink: true},
		// A TextInput's own buttons are small and quiet, and do not take the text's room.
		Button: Style{Direction: Row, Align: Center, Justify: Center, Width: Px(22), Height: Px(22),
			NoShrink: true, Radius: 4, TextColor: t.TextMuted},
		ButtonHover: Style{Background: t.SurfaceHover, TextColor: t.Text},
	}
	if t.HighContrast {
		// The selection is the Highlight color with HighlightText on it, as Windows draws it.
		d.Selection = Style{Background: t.Accent, TextColor: t.AccentText}
		// A button is drawn in the text color, and in Highlight under the pointer.
		d.Button.TextColor = t.Text
		d.ButtonHover = Style{Background: t.Accent, TextColor: t.AccentText}
	}
	// A read-only field keeps its border and full-contrast text, on a fill that
	// sets it apart from an editable one. The step between surfaces is smaller in
	// the dark theme, so it takes the next one.
	// Under high contrast it keeps the window color, as every field does there:
	// the theme's surfaces are system colors such as Highlight.
	switch {
	case t.HighContrast:
	case t.Dark:
		d.FrameReadOnly = Style{Background: t.SurfaceActive}
	default:
		d.FrameReadOnly = Style{Background: t.SurfaceHover}
	}
	if !lay.disabled {
		d.Frame.Cursor = CursorText
	}
	switch {
	case lay.multiline:
		d.Frame.Align, d.Frame.MinHeight, d.Frame.Padding = Start, Auto, XY(10, 8)
	case lay.size != sizeDefault:
		h, px, fs := lay.size.field()
		d.Frame.MinHeight, d.Frame.Padding, d.Frame.FontSize = Px(h), XY(px, 0), fs
	}
	if t.HighContrast {
		d.FrameInvalid.BorderColor = t.Text
		d.FrameDisabled = Style{BorderColor: t.Disabled, TextColor: t.Disabled}
		if lay.disabled {
			d.Text.TextColor = t.Disabled
		}
	} else {
		d.FrameDisabled = Style{Opacity: 0.5, BorderColor: t.Border}
	}
}

// resolveField sets st to the look of a text frame with layout lay: the defaults,
// merged with the theme's Field and then the instance's Styles. Under high
// contrast the two overrides are plain (see plainStyle).
func resolveField(ctx *Context, lay fieldLayout, inst, st *FieldStyle) {
	t := ctx.Theme()
	fieldDefaults(st, t, lay)
	st.layered(ctx,
		themeLayer(&t.Field), instanceLayer(inst))
}

// fieldOptions are shared by TextInput, TextArea and NumberInput.
type fieldOptions struct {
	value       *Signal[string]
	placeholder string
	name        string // the accessible name, see Label
	labelledBy  []string
	describedBy []string
	icon        *icons.Icon
	leadingEl   Element // drawn in the Leading part, after the icon (see Leading)
	trailingEl  Element // drawn in the Trailing part, after the text (see Trailing)
	onSubmit    func(string)
	onChange    func(string)
	onKeyDown   func(*KeyEvent)         // see TextInputElement.OnKeyDown
	onPasteImg  func(image.Image)       // see OnPasteImage
	onBlur      func()                  // set by NumberInput, which checks its text on blur
	onCancel    func()                  // set by DataGrid, which ends an edit on Escape in place of Cancel
	description string                  // set by DataGrid, to say why the last save failed (a literal, not a key)
	onStep      func(dir int)           // set by NumberInput, for Up and Down
	readOnly    bool                    // see ReadOnly
	masked      bool                    // see TextInputElement.Masked
	revealable  bool                    // see TextInputElement.Revealable
	clearable   bool                    // see TextInputElement.Clearable
	format      *InputFormat            // see TextInputElement.Format
	purpose     TextPurpose             // see TextInputElement.Purpose
	purposeSet  bool                    // Purpose was called
	autofill    Autofill                // see TextInputElement.Autofill
	accept      func(string) bool       // see TextInputElement.Accept
	marks       func(string) []TextMark // see TextAreaElement.Marks
	tooltip     string                  // shown over the frame; the field's description when it has none
	disabled    bool                    // see Disabled
	styles      FieldStyle              // the instance's parts: from Styles, and the frame's Style
	key         string
	borderless  bool
	ctlSize     controlSize // see Small and Large
	autoFocus   bool
	handle      *FocusHandle
	widget      string              // the widget this field is, for the part names (see asPart)
	align       Alignment           // where a single-line text sits in the field, zero for Start (NumberInput's Align)
	trailing    Element             // drawn inside the frame's right edge, after the text (NumberInput's stacked spin buttons)
	overlays    []Element           // laid over the frame's edges, after the text, out of its flow (NumberInput's inline spin buttons)
	rules       []Validator[string] // the validators of the value (see Validate)
	wire        fieldWire           // what a Field gives the control (see Field)
	size        sizing              // the frame's sizes, from the sizing methods (see Sizing in docs/styling.md)
}

// formCheck and formWire make a text field a formControl (see Field).
func (f *fieldOptions) formCheck() error { return firstError(f.value.Get(), f.rules) }

func (ti *TextInputElement) formWire(w fieldWire) Element {
	c := new(TextInputElement)
	copyLarge(c, ti)
	c.wire = w
	return c
}

func (ta *TextAreaElement) formWire(w fieldWire) Element {
	c := new(TextAreaElement)
	copyLarge(c, ta)
	c.wire = w
	return c
}

// TextInputElement is a single-line text field bound to a string signal.
// It supports selection (mouse, Shift+arrows, double-click), clipboard,
// undo/redo, word navigation (Ctrl+arrows) and any script.
type TextInputElement struct{ fieldOptions }

// TextInput creates a text field that reads and writes value.
func TextInput(value *Signal[string]) *TextInputElement {
	return &TextInputElement{fieldOptions{value: value, widget: "TextInput"}}
}

func (*TextInputElement) isElement()            {}
func (ti *TextInputElement) elementKey() string { return ti.key }

// Key identifies the text input among its siblings (see DivElement.Key).
func (ti *TextInputElement) Key(k string) *TextInputElement { ti.key = k; return ti }

// Placeholder sets the text shown while the field is empty.
func (ti *TextInputElement) Placeholder(s string) *TextInputElement { ti.placeholder = s; return ti }

// Label names the field for assistive technology. A field has no visible
// name of its own, so it should be given one; the placeholder is not used.
func (ti *TextInputElement) Label(s string) *TextInputElement { ti.name = s; return ti }

// LabelledBy names the field by the text of the elements with the given keys,
// such as a visible label above it (see DivElement.LabelledBy).
func (ti *TextInputElement) LabelledBy(keys ...string) *TextInputElement {
	ti.labelledBy = keys
	return ti
}

// DescribedBy describes the field by the text of the elements with the given keys.
func (ti *TextInputElement) DescribedBy(keys ...string) *TextInputElement {
	ti.describedBy = keys
	return ti
}

// Icon sets an icon drawn inside the field, before the text.
func (ti *TextInputElement) Icon(ic *icons.Icon) *TextInputElement { ti.icon = ic; return ti }

// OnSubmit sets the function that runs with the text when Enter is pressed.
func (ti *TextInputElement) OnSubmit(fn func(string)) *TextInputElement { ti.onSubmit = fn; return ti }

// OnChange sets the function that runs with the text on each change.
func (ti *TextInputElement) OnChange(fn func(string)) *TextInputElement { ti.onChange = fn; return ti }

// OnKeyDown sets the function that runs on each key press while the field has
// focus, before the field handles the key. The field's own keys (typing, arrows,
// Enter, Ctrl+A...) still come after it. Calling e.StopPropagation keeps the field
// from handling the key, so an app can take a key the field would use, such as
// Shift+Enter for a search's previous match.
func (ti *TextInputElement) OnKeyDown(fn func(*KeyEvent)) *TextInputElement {
	ti.onKeyDown = fn
	return ti
}

// ReadOnly shows the text without letting it change: the field can still be
// focused, and its text selected and copied. Assistive technology reports it as
// read-only. Its frame is the FrameReadOnly part.
func (ti *TextInputElement) ReadOnly(on bool) *TextInputElement { ti.readOnly = on; return ti }

// Masked draws a bullet (•) in place of each character, as a password box does.
// The caret and the selection still move by characters. Copy and cut do nothing,
// so the text stays off the clipboard, while paste works. A word is the whole
// text, since its words are not shown: a double-click selects it all, and
// Ctrl+Left, Ctrl+Right, Ctrl+Backspace and Ctrl+Delete go to the start or the
// end. An input method's composition is not shown in the field: the text that it
// confirms is typed as typed text is, as in an OTPInput. Assistive technology
// reads the field as a password field, whose value is a bullet for each character.
func (ti *TextInputElement) Masked() *TextInputElement { ti.masked = true; return ti }

// Revealable adds a button after the text of a Masked field that shows the text
// and masks it again, as the reveal button of a Windows password box does; Alt+F8
// does the same while the field has focus. The button is not a Tab stop, and
// pressing it leaves the focus in the field. Assistive technology reads it as a
// toggle button named Strings.ShowPassword, or HidePassword while the text is
// shown, which is pressed while the text is shown. A shown text is drawn and read
// as it is, but copy and cut still do nothing and the field is still a password
// field. The button is drawn in the Button part, inside the Trailing part and
// before the Trailing element. Without Masked, Revealable does nothing.
func (ti *TextInputElement) Revealable() *TextInputElement { ti.revealable = true; return ti }

// Clearable adds a small X button after the text while the field has text. A
// click on it clears the text, runs OnChange with "", and leaves the focus in the
// field. Escape clears the text too, when the field has text; with the field
// empty, Escape does what it does in any field (it leaves the field, or closes the
// modal). The button is not a Tab stop, and assistive technology reads it as a
// button named Strings.Clear. A read-only or disabled field shows no button. The
// button is drawn in the Button part, inside the Trailing part: the clear button,
// then the reveal button (see Revealable), then the Trailing element.
func (ti *TextInputElement) Clearable() *TextInputElement { ti.clearable = true; return ti }

// Format shows the text in the shape f as the user types it, such as a phone number
// (TemplateFormat("(999) 999-9999")) or a number with the locale's separators
// (NumberFormat). The signal holds the raw value: "5551234567" for (555) 123-4567,
// and "-1234.5" for -1,234.5. Characters the format does not take are not typed, a
// paste takes what fits, and the caret moves over the slots, not the literals. A
// template draws its slots not filled yet as _ after the text, in the placeholder's
// color; an empty field draws them while it has focus, and its placeholder, when it
// has one, while it has not. Leaving the field puts a number in its shortest form
// ("12." becomes "12"). Copy copies the text as shown, and assistive technology
// reads it as shown, so say what the format is in the Tooltip or the Label too.
// Validate sees the raw value; Complete checks that it is complete. With Masked,
// the field draws a bullet for each character, without the literals.
func (ti *TextInputElement) Format(f InputFormat) *TextInputElement {
	ti.format = nil
	if !f.zero() {
		ti.format = &f
	}
	return ti
}

// Accept sets the function that decides whether an edit by the user may change the
// text: fn gets the raw value the edit would make (after the Format took the edit),
// and when it returns false nothing changes: no OnChange and no undo step, and the
// caret stays where it was. It runs on typing, an input method's result, paste,
// delete, cut and a value set by assistive technology. The empty text is always
// accepted, and undo, redo and the app's own Set are not checked. Since fn sees the
// text as it is being typed, a regular expression used here must match the start of
// a valid text too: ^[0-9]{0,5}$, not ^[0-9]{5}$ (use Validate for the whole text).
func (ti *TextInputElement) Accept(fn func(next string) bool) *TextInputElement {
	ti.accept = fn
	return ti
}

// OnPasteImage runs fn with the image on the clipboard when the user pastes
// (Ctrl+V or the Paste action) and the clipboard holds an image but no text,
// as when a screenshot is pasted into a message box. Without it, such a paste
// does nothing. A read-only or disabled field ignores it.
func (ti *TextInputElement) OnPasteImage(fn func(image.Image)) *TextInputElement {
	ti.onPasteImg = fn
	return ti
}

// Tooltip shows s below the field after the pointer rests on it. Assistive
// technology reads it as the field's description, unless it has another.
func (ti *TextInputElement) Tooltip(s string) *TextInputElement { ti.tooltip = s; return ti }

// Disabled shows the text but takes the field out of use: it can't be focused,
// selected or changed. Its frame is the FrameDisabled part.
func (ti *TextInputElement) Disabled(d bool) *TextInputElement { ti.disabled = d; return ti }

// Style is merged into the Frame part of the field, over the Styles of the
// instance: Padding, Margin, Radius, Background and BorderColor/BorderWidth apply
// to the frame, and FontSize, FontWeight, FontFamily and TextColor are inherited
// by the text inside. A size set here is overridden by the sizing methods (Width
// and the others); see Sizing in docs/styling.md. It is the same as
// Styles(FieldStyle{Frame: s}).
func (ti *TextInputElement) Style(s Style) *TextInputElement { return ti.styleOf(&s) }

func (ti *TextInputElement) styleOf(s *Style) *TextInputElement {
	ti.styles.Frame.mergeFrom(s, false)
	return ti
}

// LayoutSpring moves the field to a new place in the layout as the spring s, as
// DivElement.LayoutSpring does. It is the same as Style(Style{LayoutSpring: s}).
func (ti *TextInputElement) LayoutSpring(s Spring) *TextInputElement {
	return ti.styleOf(&Style{LayoutSpring: s})
}

// Styles sets the look of the parts of the field, for this instance only. Set
// fields win over the theme's Field and the defaults; see FieldStyle and
// docs/styling.md. Calling Styles again merges with the earlier values.
func (ti *TextInputElement) Styles(s FieldStyle) *TextInputElement { return ti.stylesOf(&s) }

func (ti *TextInputElement) stylesOf(s *FieldStyle) *TextInputElement {
	ti.styles.mergeFrom(s, false)
	return ti
}

// Leading puts el inside the frame before the text, after the icon (see Icon).
// It is drawn in the Leading part.
func (ti *TextInputElement) Leading(el Element) *TextInputElement { ti.leadingEl = el; return ti }

// Trailing puts el inside the frame after the text, such as a button. It is
// drawn in the Trailing part.
func (ti *TextInputElement) Trailing(el Element) *TextInputElement { ti.trailingEl = el; return ti }

// Small makes a compact field (28px tall, 13px text), matching Button.Small.
func (ti *TextInputElement) Small() *TextInputElement { ti.ctlSize = sizeSmall; return ti }

// Large makes the field larger: 40 px high with 16 px text, like Button.Large.
// Small and Large replace each other.
func (ti *TextInputElement) Large() *TextInputElement { ti.ctlSize = sizeLarge; return ti }

// Mono shows the text in the monospace font, as TextElement.Mono does, for
// code, paths and IDs. It is the same as
// Styles(FieldStyle{Text: Style{FontFamily: "mono"}}), so it wins over the
// theme's Field, and of it and a Styles call that sets a FontFamily, the later
// call wins.
func (ti *TextInputElement) Mono() *TextInputElement {
	return ti.stylesOf(&FieldStyle{Text: Style{FontFamily: "mono"}})
}

// The sizing methods give the field's frame a size. A field is textFieldWidth wide
// by default, so Width(Full) fills its container, and the frame never shrinks below
// the room for a few characters (see MinWidth). See Sizing in docs/styling.md.
func (ti *TextInputElement) Width(l Length) *TextInputElement { ti.size.setWidth(l); return ti }

// Height sets the height of the text input.
func (ti *TextInputElement) Height(l Length) *TextInputElement { ti.size.setHeight(l); return ti }

// MinWidth sets the smallest width of the text input.
func (ti *TextInputElement) MinWidth(l Length) *TextInputElement { ti.size.setMinWidth(l); return ti }

// MinHeight sets the smallest height of the text input.
func (ti *TextInputElement) MinHeight(l Length) *TextInputElement { ti.size.setMinHeight(l); return ti }

// MaxWidth sets the largest width of the text input.
func (ti *TextInputElement) MaxWidth(l Length) *TextInputElement { ti.size.setMaxWidth(l); return ti }

// MaxHeight sets the largest height of the text input.
func (ti *TextInputElement) MaxHeight(l Length) *TextInputElement { ti.size.setMaxHeight(l); return ti }

// Grow makes the text input take a share of the free space on its parent's main axis.
func (ti *TextInputElement) Grow(f float32) *TextInputElement { ti.size.setGrow(f); return ti }

// GridSpan sets how many columns and rows the text input covers in its parent's grid.
func (ti *TextInputElement) GridSpan(cols, rows int) *TextInputElement {
	ti.size.setSpan(cols, rows)
	return ti
}

// Borderless drops the field's frame and padding, for inputs that should
// look like plain text until clicked (titles, inline renames). The Frame part
// is not drawn, so its styles do not apply.
func (ti *TextInputElement) Borderless() *TextInputElement { ti.borderless = true; return ti }

// AutoFocus focuses the field when it first appears.
func (ti *TextInputElement) AutoFocus() *TextInputElement { ti.autoFocus = true; return ti }

// FocusHandle lets code focus the field (see NewFocusHandle).
func (ti *TextInputElement) FocusHandle(h *FocusHandle) *TextInputElement { ti.handle = h; return ti }

// Validate sets the validators of the text: the field shows the first error of
// them once the user has changed the text and left the field, and on submit when
// it is in a Form (see Field and Validator). An empty text passes MinLength and
// Pattern, so pair those with Required when the field must be filled in.
func (ti *TextInputElement) Validate(rules ...Validator[string]) *TextInputElement {
	ti.rules = rules
	return ti
}

func (ti *TextInputElement) expand(ctx *Context) Element {
	lay := fieldLayout{size: ti.ctlSize, disabled: ti.disabled, width: Px(textFieldWidth * textScale(ctx))}
	var st FieldStyle
	resolveField(ctx, lay, &ti.styles, &st)
	return ti.fieldOptions.expand(ctx, &st, false, 0)
}

// TextAreaElement is a multi-line text editor bound to a string signal. It
// wraps lines and grows with its content. With a Height or MaxHeight (or Grow
// in a bounded room) it grows up to that height and then scrolls its text inside
// its frame. It keeps the caret visible, in its own frame and in the scrolling
// ancestors around it.
type TextAreaElement struct {
	fieldOptions
	minRows int
}

// TextArea creates a multi-line editor that reads and writes value.
func TextArea(value *Signal[string]) *TextAreaElement {
	return &TextAreaElement{fieldOptions: fieldOptions{value: value, widget: "TextArea"}, minRows: 3}
}

func (*TextAreaElement) isElement()            {}
func (ta *TextAreaElement) elementKey() string { return ta.key }

// Key identifies the text area among its siblings (see DivElement.Key).
func (ta *TextAreaElement) Key(k string) *TextAreaElement { ta.key = k; return ta }

// Placeholder sets the text shown while the area is empty.
func (ta *TextAreaElement) Placeholder(s string) *TextAreaElement { ta.placeholder = s; return ta }

// Label names the field for assistive technology; see TextInputElement.Label.
func (ta *TextAreaElement) Label(s string) *TextAreaElement { ta.name = s; return ta }

// LabelledBy names the editor by the text of the elements with the given keys;
// see TextInputElement.LabelledBy.
func (ta *TextAreaElement) LabelledBy(keys ...string) *TextAreaElement {
	ta.labelledBy = keys
	return ta
}

// DescribedBy describes the editor by the text of the elements with the given keys.
func (ta *TextAreaElement) DescribedBy(keys ...string) *TextAreaElement {
	ta.describedBy = keys
	return ta
}

// OnChange sets the function that runs with the text on each change.
func (ta *TextAreaElement) OnChange(fn func(string)) *TextAreaElement { ta.onChange = fn; return ta }

// OnKeyDown sets the function that runs on each key press while the area has
// focus, before the area handles the key; see TextInput.OnKeyDown. Calling
// e.StopPropagation keeps the area from handling the key.
func (ta *TextAreaElement) OnKeyDown(fn func(*KeyEvent)) *TextAreaElement {
	ta.onKeyDown = fn
	return ta
}

// ReadOnly shows the text without letting it change: the field can still be
// focused, and its text selected and copied. Assistive technology reports it as
// read-only. Its frame is the FrameReadOnly part.
func (ta *TextAreaElement) ReadOnly(on bool) *TextAreaElement { ta.readOnly = on; return ta }

// OnPasteImage runs fn with the image on the clipboard when the user pastes
// and the clipboard holds an image but no text (see TextInputElement.OnPasteImage).
func (ta *TextAreaElement) OnPasteImage(fn func(image.Image)) *TextAreaElement {
	ta.onPasteImg = fn
	return ta
}

// Marks styles the text as it is edited: fn returns the marks of a value (see
// TextMark), such as the bold and code of markdown, and runs once each time the
// text area is built with a new value. Syntax marks hide until the caret comes
// to them, so the text reads as formatted while the value keeps its syntax:
// what is copied, read by assistive technology and set in the signal is the
// value as typed. markdown.EditMarks gives the marks of markdown.
func (ta *TextAreaElement) Marks(fn func(value string) []TextMark) *TextAreaElement {
	ta.marks = fn
	return ta
}

// Tooltip shows s below the field after the pointer rests on it. Assistive
// technology reads it as the field's description, unless it has another.
func (ta *TextAreaElement) Tooltip(s string) *TextAreaElement { ta.tooltip = s; return ta }

// Disabled shows the text but takes the field out of use: it can't be focused,
// selected or changed. Its frame is the FrameDisabled part.
func (ta *TextAreaElement) Disabled(d bool) *TextAreaElement { ta.disabled = d; return ta }

// Style is merged into the Frame part of the editor, as for TextInputElement.Style.
func (ta *TextAreaElement) Style(s Style) *TextAreaElement { return ta.styleOf(&s) }

func (ta *TextAreaElement) styleOf(s *Style) *TextAreaElement {
	ta.styles.Frame.mergeFrom(s, false)
	return ta
}

// LayoutSpring moves the editor to a new place in the layout as the spring s, as
// DivElement.LayoutSpring does. It is the same as Style(Style{LayoutSpring: s}).
func (ta *TextAreaElement) LayoutSpring(s Spring) *TextAreaElement {
	return ta.styleOf(&Style{LayoutSpring: s})
}

// The sizing methods give the editor's frame a size, as for TextInput. A text area
// is textFieldWidth wide by default.
func (ta *TextAreaElement) Width(l Length) *TextAreaElement { ta.size.setWidth(l); return ta }

// Height sets the height of the text area.
func (ta *TextAreaElement) Height(l Length) *TextAreaElement { ta.size.setHeight(l); return ta }

// MinWidth sets the smallest width of the text area.
func (ta *TextAreaElement) MinWidth(l Length) *TextAreaElement { ta.size.setMinWidth(l); return ta }

// MinHeight sets the smallest height of the text area.
func (ta *TextAreaElement) MinHeight(l Length) *TextAreaElement { ta.size.setMinHeight(l); return ta }

// MaxWidth sets the largest width of the text area.
func (ta *TextAreaElement) MaxWidth(l Length) *TextAreaElement { ta.size.setMaxWidth(l); return ta }

// MaxHeight sets the largest height of the text area. A text area grows with
// its text up to it, and then scrolls the text.
func (ta *TextAreaElement) MaxHeight(l Length) *TextAreaElement { ta.size.setMaxHeight(l); return ta }

// Grow makes the text area take a share of the free space on its parent's main axis.
func (ta *TextAreaElement) Grow(f float32) *TextAreaElement { ta.size.setGrow(f); return ta }

// GridSpan sets how many columns and rows the text area covers in its parent's grid.
func (ta *TextAreaElement) GridSpan(cols, rows int) *TextAreaElement {
	ta.size.setSpan(cols, rows)
	return ta
}

// MinRows sets the minimum height in lines (default 3).
func (ta *TextAreaElement) MinRows(n int) *TextAreaElement { ta.minRows = n; return ta }

// Mono shows the text in the monospace font, as TextElement.Mono does, for
// code and logs. It is the same as
// Styles(FieldStyle{Text: Style{FontFamily: "mono"}}); see TextInputElement.Mono.
func (ta *TextAreaElement) Mono() *TextAreaElement {
	return ta.Styles(FieldStyle{Text: Style{FontFamily: "mono"}})
}

// Borderless drops the frame and padding, for full-pane editors. The Frame part
// is not drawn, so its styles do not apply.
func (ta *TextAreaElement) Borderless() *TextAreaElement { ta.borderless = true; return ta }

// Styles sets the look of the parts of the editor, for this instance only; see
// TextInputElement.Styles.
func (ta *TextAreaElement) Styles(s FieldStyle) *TextAreaElement {
	ta.styles.mergeFrom(&s, false)
	return ta
}

// Leading puts el inside the frame before the text. It is drawn in the Leading
// part; see TextInputElement.Leading.
func (ta *TextAreaElement) Leading(el Element) *TextAreaElement { ta.leadingEl = el; return ta }

// Trailing puts el inside the frame after the text. It is drawn in the Trailing
// part; see TextInputElement.Trailing.
func (ta *TextAreaElement) Trailing(el Element) *TextAreaElement { ta.trailingEl = el; return ta }

// AutoFocus focuses the editor when it first appears.
func (ta *TextAreaElement) AutoFocus() *TextAreaElement { ta.autoFocus = true; return ta }

// FocusHandle lets code focus the editor (see NewFocusHandle).
func (ta *TextAreaElement) FocusHandle(h *FocusHandle) *TextAreaElement { ta.handle = h; return ta }

// Validate sets the validators of the text; see TextInputElement.Validate.
func (ta *TextAreaElement) Validate(rules ...Validator[string]) *TextAreaElement {
	ta.rules = rules
	return ta
}

func (ta *TextAreaElement) expand(ctx *Context) Element {
	lay := fieldLayout{multiline: true, disabled: ta.disabled, width: Px(textFieldWidth * textScale(ctx))}
	var st FieldStyle
	resolveField(ctx, lay, &ta.styles, &st)
	return ta.fieldOptions.expand(ctx, &st, true, ta.minRows)
}

// focusFrame focuses a field's text for a press on the field's frame (its
// padding or icon). A right press leaves focus to the text itself, which takes
// it before its context menu opens (see editorContextPress): asked for here, the
// focus would come after the menu's and take the keyboard from it.
func focusFrame(h *FocusHandle, e *MouseEvent) {
	if e.Button != input.ButtonRight {
		h.Focus()
	}
}

// expand returns the field's frame with its editor, in the look st. The frame
// is the Frame part, and the content before and after the text is in the
// Leading and Trailing parts. A borderless field draws no Frame part.
func (f *fieldOptions) expand(ctx *Context, st *FieldStyle, multiline bool, minRows int) *DivElement {
	t := ctx.Theme()
	// What a Field gives the field replaces or adds to what the field was given. An
	// invalid frame also stays while the field has focus, so the danger color is not
	// hidden by the focus color (as in the grid's editor).
	w := f.wire
	if w.invalid {
		// The look is the caller's, so the invalid frame goes into a copy.
		inv := new(FieldStyle)
		copyLarge(inv, st)
		inv.Frame.mergeFrom(&st.FrameInvalid, false)
		copyLarge(&inv.FrameFocusWithin, &st.FrameInvalid)
		st = inv
	}
	name, labelledBy, description := f.name, f.labelledBy, f.description
	if w.label != "" {
		name, labelledBy = w.label, w.labelledBy
	}
	if w.description != "" {
		description = w.description
	}
	if description == "" {
		// A tooltip says more about the field, so assistive technology reads it as
		// the description, as it does for a Div's tooltip.
		description = f.tooltip
	}
	describedBy := slices.Concat(f.describedBy, w.describedBy)
	onChange, onBlur, onSubmit := f.onChange, f.onBlur, f.onSubmit
	if w.onEdit != nil {
		change := f.onChange
		onChange = func(s string) {
			if change != nil {
				change(s)
			}
			w.onEdit()
		}
	}
	if w.onBlur != nil {
		blur := f.onBlur
		onBlur = func() {
			if blur != nil {
				blur()
			}
			w.onBlur()
		}
	}
	if w.onEnter != nil {
		submit := f.onSubmit
		onSubmit = func(s string) {
			if submit != nil {
				submit(s)
			}
			w.onEnter()
		}
	}
	// Reading the value subscribes this field, so it re-renders (and
	// re-measures) when the text changes.
	f.value.Get()
	ctxState := ctx.state()
	h := f.handle
	if w.handle != nil {
		h = w.handle
	}
	if h == nil {
		if ctxState.focus == nil {
			ctxState.focus = NewFocusHandle()
		}
		h = ctxState.focus
	}
	// A revealable field keeps whether it shows its text with the field, and reading
	// it subscribes the field, as the value does.
	revealable := f.masked && f.revealable && !f.disabled
	revealed := false
	if revealable {
		if ctxState.revealed == nil {
			ctxState.revealed = NewSignal(false)
		}
		revealed = ctxState.revealed.Get()
	}
	ed := &editorElement{
		value: f.value, placeholder: f.placeholder, name: name, labelledBy: labelledBy, describedBy: describedBy, multiline: multiline,
		onSubmit: onSubmit, onChange: onChange, onKeyDown: f.onKeyDown, onBlur: onBlur, onCancel: f.onCancel, description: description,
		onStep: f.onStep, autoFocus: f.autoFocus, handle: h, invalid: w.invalid, required: w.required, align: f.align,
		style: Style{Grow: 1}.Merge(st.Text), selection: st.Selection.Background, selectionText: st.Selection.TextColor,
		placeholderColor: st.Placeholder.TextColor, part: f.widget + ".Text",
		readOnly: f.readOnly, disabled: f.disabled, onPasteImage: f.onPasteImg,
		password: f.masked, revealed: revealed, clearable: f.clearable, format: f.format, accept: f.accept,
		marks: f.marks, purpose: f.purpose, autofill: f.autofill,
	}
	switch {
	case f.purposeSet:
	case f.autofill != "" && f.autofill != AutofillOff:
		ed.purpose = f.autofill.purpose()
	case f.format != nil:
		ed.purpose = PurposeVerbatim
	}
	if f.autofill == "" && !multiline && !f.masked {
		// An email address and a phone number are what the browser fills them
		// with; AutofillOff, as any other Autofill, keeps a field from it.
		switch ed.purpose {
		case PurposeEmail:
			ed.autofill = AutofillEmail
		case PurposeTel:
			ed.autofill = AutofillTel
		}
	}
	if multiline && minRows > 0 {
		size := t.FontSize
		if st.Frame.FontSize > 0 {
			size = st.Frame.FontSize
		}
		if st.Text.FontSize > 0 {
			size = st.Text.FontSize
		}
		ed.style.MinHeight = Px(float32(minRows) * size * float32(ctx.TextScale()) / 100 * 1.4)
	}
	var box *DivElement
	switch {
	case f.borderless && f.disabled:
		box = Div().Row().Align(Start).Gap(8)
	case f.borderless:
		box = Div().Row().Align(Start).Gap(8).Cursor(CursorText).KeepFocus().
			OnMouseDown(func(e *MouseEvent) { focusFrame(h, e) })
	case f.disabled:
		// A disabled field takes no pointer input, so it has no hover state.
		box = Div().asPart(f.widget + ".Frame").styleOf(&st.Frame).styleOf(&st.FrameDisabled).Cursor(CursorDefault)
	case f.readOnly:
		// A read-only field is not edited, so it has no hover state either.
		box = Div().asPart(f.widget + ".Frame").styleOf(&st.Frame).styleOf(&st.FrameReadOnly).
			focusWithinOf(&st.FrameFocusWithin).KeepFocus().
			OnMouseDown(func(e *MouseEvent) { focusFrame(h, e) })
	default:
		// Clicks on the frame (padding, icon) still focus the text. The press itself leaves
		// focus alone (KeepFocus), so a focused field is not blurred and focused again.
		box = Div().asPart(f.widget + ".Frame").styleOf(&st.Frame).
			hoverOf(&st.FrameHover).focusWithinOf(&st.FrameFocusWithin).KeepFocus().
			OnMouseDown(func(e *MouseEvent) { focusFrame(h, e) })
	}
	box.Tooltip(f.tooltip)
	// A currency field shows the currency's symbol where the region settings put it.
	// The field's label names what the amount is, so the symbol is drawn only.
	var symBefore, symAfter Element
	if f.format != nil && f.format.opts.Currency {
		sym, after := CurrencySymbol()
		el := Div().AccessHidden().Child(Text(sym))
		if after {
			symAfter = el
		} else {
			symBefore = el
		}
	}
	if f.icon != nil || f.leadingEl != nil || symBefore != nil {
		lead := Div().asPart(f.widget + ".Leading").styleOf(&st.Leading)
		if f.icon != nil {
			// The icon takes the Leading part's text color, as text does.
			lead.Child(Icon(f.icon).Size(16))
		}
		if f.leadingEl != nil {
			lead.Child(f.leadingEl)
		}
		if symBefore != nil {
			lead.Child(symBefore)
		}
		box.Child(lead)
	}
	box.Child(ed)
	// The field's own buttons come before the Trailing element, in the Trailing part:
	// the clear button, then the reveal button.
	var buttons []Element
	if f.clearable && !f.disabled && !f.readOnly && f.value.Peek() != "" {
		buttons = append(buttons, f.button(st, icons.X, ctx.Strings().Clear, func() {
			if f.value.Peek() != "" {
				f.value.Set("")
				if onChange != nil {
					onChange("")
				}
			}
			h.Focus()
		}))
	}
	if revealable {
		strs := ctx.Strings()
		name, ic := strs.ShowPassword, icons.Eye
		if revealed {
			name, ic = strs.HidePassword, icons.EyeOff
		}
		toggle := func() { ctxState.revealed.Set(!ctxState.revealed.Peek()) }
		// The name says what a press does, so the button reports no pressed state as well.
		buttons = append(buttons, f.button(st, ic, name, toggle))
		// Alt+F8 shows and hides the text from the keyboard, as in a WinUI PasswordBox.
		box.OnKeyDown(func(e *KeyEvent) {
			if e.Key == input.KeyF8 && e.Mods == input.ModAlt {
				e.StopPropagation()
				toggle()
			}
		})
	}
	if len(buttons) > 0 || f.trailingEl != nil || symAfter != nil {
		trail := Div().asPart(f.widget + ".Trailing").styleOf(&st.Trailing)
		if symAfter != nil {
			trail.Child(symAfter)
		}
		trail.Children(buttons...)
		if f.trailingEl != nil {
			trail.Child(f.trailingEl)
		}
		box.Child(trail)
	}
	if f.trailing != nil {
		box.Child(f.trailing)
	}
	for _, o := range f.overlays {
		box.Child(o)
	}
	box = f.size.apply(box)
	if multiline && heightBounded(&box.style) {
		// A text area grows with its text up to its Height or MaxHeight (or the
		// room it is given to Grow in), and then scrolls the text, as a textarea
		// does in a browser: the frame clips the text to its box and takes the
		// wheel, and the caret is kept in view (see revealCaret). One with no
		// bound is not a scroll container, which may shrink to nothing in a
		// column: it keeps its text's height, and the page around it scrolls.
		// The frame is no scroll area of its own to assistive technology: the
		// text field is the control, as a native text area is.
		box.ScrollY()
		box.access().plainScroll = true
	}
	return box
}

// heightBounded reports whether a box's height is limited by its style: a
// height, a largest height, or the room it grows into.
func heightBounded(s *Style) bool {
	return s.Height != Auto || s.MaxHeight != Auto || s.Grow > 0
}

// button returns one of the field's own buttons, named name, in the Button part.
// It is not a Tab stop and does not take focus, so a press on it leaves the focus
// in the field (the frame keeps it, see KeepFocus).
func (f *fieldOptions) button(st *FieldStyle, ic *icons.Icon, name string, onClick func()) *DivElement {
	return Div().asPart(f.widget + ".Button").styleOf(&st.Button).hoverOf(&st.ButtonHover).
		Role(access.RoleButton).Label(name).Tooltip(name).OnClick(onClick).
		Child(Icon(ic).Size(14))
}
