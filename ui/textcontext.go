package ui

import (
	"strings"

	"github.com/tyler-builds/jamb/internal/scene"
	"github.com/tyler-builds/jamb/internal/uihost"
)

// TextPurpose is what a text field holds. A phone's keyboard follows it: it
// corrects words and capitalizes sentences in prose, and types the rest as it
// is, with keys for what the field takes (see TextInputElement.Purpose).
type TextPurpose uint8

// The purposes of a text field. A Masked field is a password whatever its
// purpose: nothing is corrected, suggested or learned from it.
const (
	// PurposeText is prose, as a message or a note: words are corrected and
	// suggested, and sentences start with a capital. It is the default.
	PurposeText TextPurpose = iota
	// PurposeVerbatim is text typed as it is, such as a name, a command, a
	// path or code: nothing is corrected or capitalized.
	PurposeVerbatim
	purposePassword // a Masked field's
	// PurposeEmail is an email address, PurposeURL a web address, PurposeNumber
	// a whole number, PurposeDecimal a number with a decimal point and
	// PurposeTel a phone number: typed as they are, with their keys.
	PurposeEmail
	PurposeURL
	PurposeNumber
	PurposeDecimal
	PurposeTel
	// PurposeSearch is a search's query: prose, with a search key for Enter.
	PurposeSearch
	// PurposeName is a name, of a person, a place or a street: nothing is
	// corrected, and each word starts with a capital.
	PurposeName
)

// Autofill is what a browser, a password manager or a phone's keyboard may fill
// a text field with, on the web (see TextInputElement.Autofill): a token of the
// HTML autocomplete attribute. The constants are the common ones; any other
// token, such as Autofill("cc-number") or Autofill("bday"), is passed on as it
// is. The empty Autofill, the default, fills nothing, but in a Masked field, which
// takes AutofillCurrentPassword, and in a TextInput of PurposeEmail or PurposeTel,
// which takes AutofillEmail or AutofillTel. Desktop windows ignore it.
type Autofill string

// The common tokens of Autofill.
const (
	// AutofillOff asks the browser to fill nothing, not even in a Masked field,
	// which takes AutofillCurrentPassword otherwise. Browsers may still offer a
	// password.
	AutofillOff Autofill = "off"
	// AutofillName is a person's full name, AutofillGivenName the first name and
	// AutofillFamilyName the last.
	AutofillName       Autofill = "name"
	AutofillGivenName  Autofill = "given-name"
	AutofillFamilyName Autofill = "family-name"
	// AutofillUsername is an account's user name, which a password manager
	// fills with the password.
	AutofillUsername Autofill = "username"
	// AutofillCurrentPassword is the password of an account, for signing in,
	// and AutofillNewPassword a new one, for which a password manager may
	// suggest a strong password. A field with either is Masked or not, as the
	// app makes it.
	AutofillCurrentPassword Autofill = "current-password"
	AutofillNewPassword     Autofill = "new-password"
	// AutofillOneTimeCode is a code sent by text message or email, which a
	// phone's keyboard offers when it arrives (see OTPInput, which takes it).
	AutofillOneTimeCode Autofill = "one-time-code"
	// AutofillEmail is an email address, and AutofillTel a phone number with
	// its country code.
	AutofillEmail Autofill = "email"
	AutofillTel   Autofill = "tel"
	// AutofillOrganization is the name of a company or an organization.
	AutofillOrganization Autofill = "organization"
	// The parts of a postal address: the first and second lines of the street
	// address, the city, the state or province, the postal code and the
	// country's name.
	AutofillAddressLine1 Autofill = "address-line1"
	AutofillAddressLine2 Autofill = "address-line2"
	AutofillCity         Autofill = "address-level2"
	AutofillRegion       Autofill = "address-level1"
	AutofillPostalCode   Autofill = "postal-code"
	AutofillCountry      Autofill = "country-name"
)

// purpose returns the purpose of a field that a browser fills with a, when the
// field is given none: the keys and the corrections for what a holds. A field
// with AutofillOff, or none, keeps the purpose it has without one, which this
// does not give (see fieldOptions).
func (a Autofill) purpose() TextPurpose {
	switch a {
	case AutofillName, AutofillGivenName, AutofillFamilyName, AutofillAddressLine1, AutofillAddressLine2, AutofillCity,
		AutofillRegion, AutofillCountry, AutofillOrganization:
		return PurposeName
	case AutofillEmail:
		return PurposeEmail
	case AutofillTel:
		return PurposeTel
	case AutofillOneTimeCode:
		return PurposeNumber
	}
	return PurposeVerbatim
}

// The keys that Enter is labeled with on a phone's keyboard, as
// platform.EnterKey numbers them.
const (
	enterNewLine uint8 = iota
	enterDone
	enterGo
	enterSend
	enterSearch
)

// Purpose says what the field holds, for a phone's keyboard: whether it corrects
// words and capitalizes sentences, and which keys it shows (see TextPurpose).
// The default is PurposeText. A field with a Format types as PurposeVerbatim
// unless it is given another. A TextInput of PurposeEmail or PurposeTel is
// filled with the user's email address or phone number, on the web, unless it
// is given another Autofill, such as AutofillOff (see Autofill).
func (ti *TextInputElement) Purpose(p TextPurpose) *TextInputElement {
	ti.purpose, ti.purposeSet = p, true
	return ti
}

// Autofill says what a browser, a password manager or a phone's keyboard may
// fill the field with, on the web: AutofillUsername and AutofillCurrentPassword
// for signing in, AutofillEmail, AutofillName or an address's parts for a form
// about the user, AutofillOneTimeCode for a code sent to them (see Autofill).
// The text the browser fills in replaces the field's text, as one edit, which
// Undo takes back.
// A field with Autofill and no Purpose takes the purpose of what it holds:
// PurposeName for a name or an address, PurposeEmail, PurposeTel, PurposeNumber
// for a one-time code, and PurposeVerbatim for the rest; AutofillOff leaves the
// purpose as it is without Autofill. A field with no Autofill takes one where
// its purpose or its kind says what it holds: AutofillEmail for PurposeEmail,
// AutofillTel for PurposeTel, and AutofillCurrentPassword for a Masked field.
// Give it AutofillOff for a field the user's own details do not belong in, as
// the email address of someone else. A phone number filled into a field with a
// template keeps the digits that fit the template's end, leaving out a country
// code it does not take. Desktop windows ignore it.
func (ti *TextInputElement) Autofill(a Autofill) *TextInputElement {
	ti.autofill = a
	return ti
}

// Purpose says what the text area holds; see TextInputElement.Purpose.
func (ta *TextAreaElement) Purpose(p TextPurpose) *TextAreaElement {
	ta.purpose, ta.purposeSet = p, true
	return ta
}

// hostTextContext reports the focused text field, its text and its selection,
// and what it holds, for a window whose input methods read and edit the text
// around the caret (see platform.TextContextWindow). A field shows its text
// only when an input method's edits can go into it as they are: not a masked
// field, one with a format, which changes what is typed, or a read-only one.
// An element that takes text input itself (see IME), such as a code editor,
// shows none and types verbatim, unless it says what it takes (see typedText),
// as a one-time code input does. A field reports what a browser may fill it with
// (see TextInputElement.Autofill), and where it shows its text, though it shows
// none.
func (rt *Runtime) hostTextContext() uihost.TextContext {
	n := rt.byID[rt.focusID]
	if n == nil {
		return uihost.TextContext{}
	}
	if n.editor == nil || n.st == nil || n.st.edit == nil {
		if n.div == nil || n.div.h.onTextInput == nil {
			return uihost.TextContext{}
		}
		if t := n.div.watch; t != nil && t.typed != nil {
			return uihost.TextContext{Focused: true, Purpose: uint8(t.typed.purpose), Autofill: string(t.typed.autofill),
				Enter: t.typed.enter}
		}
		return uihost.TextContext{Focused: true, Purpose: uint8(PurposeVerbatim), Multiline: true}
	}
	e := n.editor
	c := uihost.TextContext{Focused: true, Purpose: uint8(e.purpose), Autofill: string(e.autofill), Multiline: e.multiline}
	switch {
	case e.multiline:
		c.Enter = enterNewLine
	case e.purpose == PurposeSearch:
		c.Enter = enterSearch
	case e.onSubmit != nil:
		c.Enter = enterGo
	default:
		c.Enter = enterDone
	}
	if e.password {
		c.Purpose = uint8(purposePassword)
		if c.Autofill == "" {
			c.Autofill = string(AutofillCurrentPassword)
		}
	}
	// Where the field shows its text, which a browser's own field for it lies
	// over, though it shows the browser none of it (see platform.TextContext).
	box := rt.textBoxID == n.id && !rt.textBox.box.Empty()
	if box {
		z, b := rt.zoom, rt.textBox
		c.Box = [4]float32{b.box.X * z, b.box.Y * z, b.box.W * z, b.box.H * z}
		c.TextX, c.TextY, c.FontSize, c.LineHeight = b.x*z, b.y*z, b.size*z, b.lineHeight*z
		c.WrapWidth = b.wrap * z
	}
	if e.password || e.format != nil || e.locked() {
		return c
	}
	v := e.value.Peek()
	es := n.st.edit
	es.sync(v)
	c.Text, c.Anchor, c.Caret, c.HasText = v, es.anchor, es.caret, true
	if box {
		c.Runs, c.Faces = rt.textRuns(n)
		if c.Runs != nil {
			if rt.caretsFn == nil {
				rt.caretsFn = rt.fieldCarets
			}
			c.Carets = rt.caretsFn
		}
	}
	return c
}

// typedText is what an element that takes typed text holds, for input methods
// and a browser's autofill (see divWatch.typed): a single line, whose Enter key
// is enter, as platform.EnterKey numbers it.
type typedText struct {
	purpose  TextPurpose
	autofill Autofill
	enter    uint8
	fill     func(string) // replaces what the element holds with a browser's fill, or nil
}

// textBox is where an editor shows its text, in logical window coordinates:
// the box its lines are laid out in, as much of it as is in view; where its
// text starts (x, y), outside the box when it has scrolled; the size of its
// text as laid out and the distance between its lines; and the width its
// lines wrap at.
type textBox struct {
	box              scene.Rect
	x, y             float32
	size, lineHeight float32
	wrap             float32 // the width its lines wrap at, or 0
}

// hostTextEdit replaces the bytes from start to end of the focused field's text
// with s, and puts the caret after it: an input method's edit, such as a word it
// corrected or the period of a double space (see platform.EventTextEdit). The
// range is clamped to the text and to whole characters. Text typed at the caret
// groups with typing for undo, a deletion with deleting, and a replacement is an
// undo step of its own; the field's Accept is asked, as for typing.
func (rt *Runtime) hostTextEdit(start, end int, s string) {
	n, es, v := rt.editorOf(rt.focusID)
	if n == nil || n.editor.password || n.editor.format != nil || n.editor.locked() {
		return
	}
	start, end = clampToRune(v, start), clampToRune(v, end)
	if start > end {
		start, end = end, start
	}
	if !n.editor.multiline {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	kind := editOther
	switch {
	case start == end:
		kind = editTyping
	case s == "":
		kind = editDeleting
	}
	if start == end && s == "" {
		return
	}
	rt.editorSet(n.id, v[:start]+s+v[end:], start+len(s), kind)
	if strings.HasSuffix(s, " ") {
		es.lastKind = editOther // words are undo steps, as in editorInput
	}
}

// hostTextFill replaces all of the focused field's text with s, as a browser or
// a password manager fills a field, a masked one too (see
// platform.EventTextFill): one edit, which is an undo step of its own; a field
// with a format takes s as it takes a paste, less what comes before the part that
// fits its template (see InputFormat.fillText). An element that takes typed text
// replaces what it holds when it says how (see typedText.fill), and types s
// otherwise.
func (rt *Runtime) hostTextFill(s string) {
	n, es, v := rt.editorOf(rt.focusID)
	if n == nil {
		if d := rt.byID[rt.focusID]; d != nil && d.div != nil && d.div.h.onTextInput != nil {
			if t := d.div.watch; t != nil && t.typed != nil && t.typed.fill != nil {
				t.typed.fill(s)
			} else {
				d.div.h.onTextInput(s)
			}
		}
		return
	}
	if n.editor.locked() {
		return
	}
	if rt.composing == n.id {
		rt.dropComposition()
	}
	if f := n.editor.format; f != nil {
		s = f.fillText(s)
	}
	es.anchor, es.caret = 0, len(v)
	rt.editorInput(n.id, s, editOther, true)
	es.lastKind = editOther // the next typing is an undo step of its own
}

// hostTextSelect selects from anchor to caret in the focused field, as byte
// offsets in its text, as an input method moves the caret (see
// platform.EventTextSelect). It does nothing while an input method composes.
func (rt *Runtime) hostTextSelect(anchor, caret int) {
	n, es, v := rt.editorOf(rt.focusID)
	if n == nil || rt.composing != 0 {
		return
	}
	anchor, caret = clampToRune(v, anchor), clampToRune(v, caret)
	if es.anchor == anchor && es.caret == caret {
		return
	}
	es.anchor, es.caret = anchor, caret
	es.havePrefX = false
	rt.editorTouched(n.id)
}
