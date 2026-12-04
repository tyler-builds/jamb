// Command fields is a page of text fields for the web build's browser check
// (scripts/web/browser.cjs): on an iPhone, the editable element over each lays
// its text out as the field does, which the check compares, at every character
// boundary, with where the field puts its caret. The fields are 120 pixels
// apart, the first at the top of the page:
//
//  0. a text input;
//  1. a text area;
//  2. a text area with Markdown's marks (markdown.EditMarks), as a chat
//     composer has, whose code is monospace and whose syntax hides;
//  3. a text area with text of 18 pixels;
//  4. a user name, which a browser fills (TextInput.Autofill);
//  5. a password (a Masked TextInput);
//  6. a one-time code of six digits (OTPInput);
//  7. an email address, which a browser fills by its purpose alone;
//  8. a chat composer, as Solo's: a borderless text area with one row at least,
//     a largest height, Markdown's marks and a placeholder, in a padded,
//     bordered box with two buttons beside it, whose left edge falls 0.6 pixel
//     into a pixel, as in a centered column.
package main

import (
	"github.com/tyler-builds/jamb/app"
	"github.com/tyler-builds/jamb/markdown"
	"github.com/tyler-builds/jamb/ui"
)

func main() {
	line, area, md, big := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	user, pw, code, email := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	reply := ui.NewSignal("")
	marks := markdown.EditMarks(markdown.EditStyle{})
	app.New().Run(app.Window{
		Title: "fields",
		Root: func(ctx *ui.Context) ui.Element {
			slot := func(el ui.Element) ui.Element {
				return ui.Div().Height(ui.Px(108)).Shrink(0).Child(el)
			}
			return ui.Div().Column().Gap(12).Padding(16).Background(ctx.Theme().Background).Grow(1).
				Child(slot(ui.TextInput(line).Label("Line").Width(ui.Px(330)))).
				Child(slot(ui.TextArea(area).Label("Area").Width(ui.Px(330)).Height(ui.Px(100)))).
				Child(slot(ui.TextArea(md).Label("Markdown").Marks(marks).Width(ui.Px(330)).Height(ui.Px(100)))).
				Child(slot(ui.TextArea(big).Label("Large").Style(ui.Style{FontSize: 18}).Width(ui.Px(330)).Height(ui.Px(100)))).
				Child(slot(ui.TextInput(user).Label("User").Autofill(ui.AutofillUsername).Width(ui.Px(330)))).
				Child(slot(ui.TextInput(pw).Label("Password").Masked().Width(ui.Px(330)))).
				Child(slot(ui.OTPInput("Code", code, 6))).
				Child(slot(ui.TextInput(email).Label("Email").Purpose(ui.PurposeEmail).Width(ui.Px(330)))).
				Child(slot(ui.Div().PaddingLeft(0.6).Child(composer(ctx, reply))))
		},
	})
}

// composer is a chat composer, built as Solo's reply box is.
func composer(ctx *ui.Context, draft *ui.Signal[string]) ui.Element {
	t := ctx.Theme()
	marks := markdown.EditMarks(markdown.EditStyle{
		Syntax: ui.Highlight{Color: t.TextSubtle},
		Code:   ui.Highlight{Color: t.Text, Background: t.Background},
		Link:   ui.Highlight{Color: t.Link},
	})
	area := ui.TextArea(draft).Placeholder("Reply to Solo…").Label("Reply").MinRows(1).Borderless().
		MaxHeight(ui.Px(220)).Width(ui.Full).Marks(marks)
	button := func() ui.Element { return ui.Div().Size(ui.Px(28), ui.Px(28)).Radius(14).Background(t.TextMuted) }
	return ui.Div().Column().Justify(ui.Center).PaddingLeft(8).PaddingRight(4).PaddingY(4).Width(ui.Px(330)).
		MinHeight(ui.Px(44)).Radius(12).Border(1, t.BorderStrong).Background(t.Surface).
		FocusWithin(ui.Style{BorderColor: t.TextSubtle}).
		Child(ui.Div().Row().Align(ui.End).Gap(8).
			Child(ui.Div().Column().Grow(1).MinWidth(ui.Px(0)).PaddingY(4).Child(area)).
			Child(button()).Child(button()))
}
