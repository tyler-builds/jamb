# Text

Rich text, selectable text, fonts and emoji. Text fields and input methods are in [input.md](input.md).

## Rich text

`ui.Rich` joins segments into one text element. It wraps, truncates and
aligns like `ui.Text`, and it is one node, so a row of mixed styles stays one
line when it is `Truncate()`d.

```go
ui.Rich(
    ui.Seg("Alex").Style(ui.Highlight{Weight: ui.FontSemibold}), // or .Bold()
    ui.Seg(" pushed to ").Color(t.TextMuted),
    ui.Link("Project Beta", openProject),   // link color; underlined on hover; a click or Enter runs openProject
    ui.Seg(" main").Mono().Background(t.Surface),
).Truncate()

// Ranges of an existing text, by byte offset (use strings.Index on the same string):
ui.Text(body).Highlight(start, end, ui.Highlight{Background: t.AccentSoft, Color: t.Text})
// Every case-insensitive match of a search query (a blank query does nothing):
ui.Text(body).HighlightMatches(query, ui.Highlight{Background: t.AccentSoft, Color: t.Text})
```

- `Highlight` has `Color`, `Background`, `Weight`, `Italic`, `Underline`,
  `Strikethrough` and `Mono`. Zero fields keep the text's own style. Later
  highlights win field by field over earlier ones and over segments.
  Offsets outside the text, or inside a UTF-8 sequence, panic and name the
  offset and the text.
- `HighlightMatches(query, h)` applies `h` to every case-insensitive match of
  `query`, found by rune comparison so the offsets stay valid for text whose
  lowercase form differs in length (İ, the Kelvin sign). A blank query leaves
  the text as it is. On a Rich text it searches the joined text.
- `Segment.Hover(h)` applies `h` while the pointer is over the segment. Only
  the paint fields (`Color`, `Background`, `Underline`, `Strikethrough`) apply;
  weight, italic and mono in a hover are ignored, so hovering never re-lays
  out the text.
- `OnClick` (and `Link`) make a segment clickable: the pointer becomes a hand
  over it. A link inside a clickable row gets the click; the row's `OnClick`
  runs only for the rest of the row.
- A clickable segment is a link for the keyboard and for assistive technology.
  Tab stops on each one, in the order of the text, a focus ring is drawn around
  its words, and Enter runs its `OnClick`. Screen readers find it as a link
  inside the text, also when the text is inside a control that is named by its
  text, such as a heading or a list item.
- `ui.LinkSegs(fn, segs...)` makes one link of several segments, for a link whose
  text mixes styles: `ui.LinkSegs(open, ui.Seg("the "), ui.Seg("guide").Bold())`.
  Placed one after another in a `Rich` text, they are one Tab stop, one focus ring,
  one link named "the guide" for assistive technology, and they underline together
  under the pointer.
- `Segment.ContextMenu(build)` gives a segment a context menu, which a right click
  on it opens, and Shift+F10 or the Menu key while the link has focus. It wins over
  the menu of an element around the text, so a row with its own menu can hold a link
  with another:

  ```go
  ui.Link("Project Beta", openProject).ContextMenu(func() []ui.MenuItem {
      return []ui.MenuItem{{Label: "Copy link", OnClick: copyProjectURL}}
  })
  ```

  A link made with `LinkSegs` needs the menu on only one of its segments; it opens
  from any of them.
- `ui.Text(...).Italic()` and segment `Italic()` use the family's italic face.
  A family without an italic face for that weight uses its upright face: there
  is no synthetic slant. Segoe UI and Consolas have italics on Windows; the
  embedded Go fonts are the fallback elsewhere.
- An app ships its own fonts with `app.New().Font(family, weight, data)`, once per
  face, and uses them with `Font(family)` on a `Text` or `FontFamily` in a `Style`:

  ```go
  //go:embed fonts/Inter-Regular.ttf
  var interRegular []byte

  app.New().Font("Inter", ui.FontRegular, interRegular).Run(app.Window{...})
  ```

  The fonts are parsed while the first window opens; data that is not a font makes
  `RunE` return an error. A registered family has upright faces only, so italic text
  in it uses the upright face.

  Registering under the name `""` replaces the UI font, and `"mono"` the monospace
  font. The app's faces then make up the whole family: a weight the app gave no face
  for uses the nearest one it gave, never the system's face of that weight. An app
  that replaces the UI font also starts sooner on Linux, since its first window
  doesn't wait for fontconfig; the system's fonts are looked up in the background for
  text that falls back to them.
- A weight the family has no face for uses the nearest face, and the heavier
  one on a tie, as Windows' DirectWrite does. Medium (500) in Segoe UI, which
  has Regular and Semibold faces, is drawn Semibold. The family's own faces
  always come before the embedded Go fonts, so text never switches typeface
  because of its weight.
- A character the text's font lacks is drawn with a fallback font. An app adds
  its own with `app.New().FallbackFont(data)`, for example an emoji font or a CJK
  font it needs on every system:

  ```go
  //go:embed fonts/NotoColorEmoji.ttf
  var emoji []byte

  app.New().FallbackFont(emoji).Run(app.Window{...})
  ```

  Fallback fonts registered this way are tried in order, before the platform's.
  On Windows, the platform's are Segoe UI Emoji and the fonts for each script.
  On Linux, fontconfig gives the UI font (`sans-serif`), the monospace font
  (`monospace`), the emoji font (`emoji`) and a font for any other character;
  without libfontconfig, jamb looks for Noto Sans and DejaVu at fixed paths, and
  uses the embedded Go fonts when they are missing. A variable UI or monospace
  font, as Fedora's Noto Sans is, gives every weight from its one file: jamb
  draws it at the weight asked for, on its weight axis.
- Emoji are drawn in color, and fade with the text color's alpha. On Windows,
  DirectWrite draws the color layers of COLR version 0 fonts, such as Segoe UI
  Emoji. Elsewhere, jamb draws COLR versions 0 and 1 (gradients included) and
  PNG bitmap glyphs (CBDT and sbix) itself, so Noto Color Emoji and Twemoji are
  in color. Fonts with only SVG color glyphs are drawn in one color.
- Rich text is display-only. `TextArea` stays single-style.

## Truncation and line limits

A text wraps to its box by default. Four calls limit it instead, and the last of them wins:

```go
ui.Text(title).Truncate()           // one line: "A long title th…"
ui.Text(path).TruncateMiddle()      // one line: "C:/Users/alex/…/views/app.go"
ui.Text(path).TruncateHead()        // one line: "…/examples/git/views/app.go"
ui.Text(body).MaxLines(3)           // wraps, three lines at most, "…" ending the third
```

- `Truncate`, `TruncateMiddle` and `TruncateHead` keep the text on one line and set its
  minimum width to zero, so it gives up room in a shrinking row (see [layout.md](layout.md)).
  `TruncateMiddle` keeps both ends, about half the room each, as AppKit's
  `NSLineBreakByTruncatingMiddle` does; use it for file paths and names. `TruncateHead`
  keeps the end. Line breaks in the text show as spaces, and spaces next to the "…" are
  left out with the middle.
- `MaxLines(n)` wraps and stops after `n` lines, with "…" ending the last when more would
  follow, as CSS `line-clamp` does. The text measures at most `n` lines tall. `MaxLines(0)`
  removes the limit.
- A text that fits is drawn as it is. One that does not is cut between grapheme clusters
  (a letter with its accents, a whole emoji), also inside a word too wide for the box, and
  is cut again to fit whenever its width changes.
- Only the drawing is cut. Selecting and copying a `Selectable` text, and its accessible
  name, keep the whole string; a selection that covers hidden characters covers the "…" that
  stands for them. Show the whole text on hover with a `Tooltip` on the text's parent where
  it matters.
- Rich text truncates the same way. The "…" takes the style of the text it follows (or, at
  the head, the text after it).
- Text fields scroll their text instead and have no truncation.

## Selectable text

Text and rich text are not selectable by default, as labels in Windows apps are
not. `Selectable()` makes one selectable, for error messages, details panes and
anything users copy from:

```go
ui.Text(err.Error()).Selectable()
ui.Rich(ui.Seg("Order "), ui.Seg(id).Mono(), ui.Seg(" shipped")).Selectable()
```

Drag selects, a double-click selects a word, a triple-click a paragraph, and
Shift+click extends. A click puts keyboard focus on the text, without making it a
Tab stop, so `Ctrl+A` selects all and `Ctrl+C` or `Ctrl+Insert` copies; the actions
are `text.select-all` and `text.copy` in the `SelectableText` key context. The
selection is drawn in the text fields' selection colors and cleared when focus
moves away. A click on a link in selectable rich text still follows the link.
A selection stays within one text element, unless the text is in a selection group.

A right click opens a menu of Copy and Select all. It focuses the text, keeps a
selection it lands in, and clears one it lands outside. The menu gives way to the
menu of an element around the text, so selectable text in a card with a
`ContextMenu` opens the card's menu.

On a touchscreen (a page on a phone, see [web.md](web.md)), a long press selects the
word under the finger, and the selection then shows a handle at each end, in a
selectable text, a text field and a text area alike: a bar with a round knob, in the
selection's color. Dragging a handle moves that end of the selection, by characters,
past the other end too, and across the texts of a selection group. The handles go when
the selection is cleared, and when a key, the mouse or a finger elsewhere is pressed; a
mouse's selection has none.

### Selecting across texts

`SelectAcross()` on a `Div` makes the selectable texts inside it one selection, as
the paragraphs of a web page are. A drag that starts in one text selects to the
pointer through the others, in tree order: the tail of the first text, all of
the texts between and the head of the last. Dragging upward works the same way.
Shift+click extends the selection into another text, and `Ctrl+A` selects the whole
group. A double-click and a triple-click still select a word and a paragraph of one
text. In a scroll container, moving the pointer past its edge during the drag
scrolls the text under the pointer into view, as a drag in a text area does, so the
selection keeps growing. Only built texts take part: the rows that a `ListOf` or
`UniformList` has not built are not in the group.

```go
ui.Div().SelectAcross().
	Child(ui.Text(title).Semibold().Selectable()).
	Child(ui.Text(body).Selectable())
```

Copy puts the selected part of each text on the clipboard. Texts side by side, such as
the cells of a table row, are separated by a tab. Items of a list (`access.RoleList`,
`RoleListItem`) and rows of a data grid are separated by a line break. Other blocks,
such as paragraphs, are separated by a blank line. A `markdown.View` is a group of its
own. Groups nest, and the outermost one wins, so a `SelectAcross` around several views,
such as the messages of a chat, joins them into one selection. A selectable text in no
group behaves as described above. `OnTextSelect` reports a group's whole selection.

## Relative time

`ui.FormatRelative(t, now)` returns how far `t` is from `now` in the user's language,
such as "3 days ago" or "in 3 hours". A time within a minute is "now", and the
calendar days before and after today are "yesterday" and "tomorrow". Minutes and
hours count from the time; days count by the calendar, so a clock change does not
shift a day. A week starts at 7 days, a month at 30 and a year at 365.

`ui.TimeAgo(t)` shows the same text from the window's clock and renders again as time
passes: every minute under an hour, every hour under a day, and daily after that. Its
tooltip and accessible description are the full date and time (`ui.FormatDate` and
`ui.FormatTime`). An off-screen one keeps no timer, and it catches up the next time its
parent renders it.

```go
ui.TimeAgo(commit.When).Key("when")
ui.Text(ui.FormatRelative(commit.When, time.Now())) // a fixed text, not refreshed
```

The words are in `ui.Strings`: `RelativeNow`, `RelativeYesterday`, `RelativeTomorrow`,
and the functions `RelativeAgo` and `RelativeIn`, which take a `RelativeUnit`
(`RelativeMinute` to `RelativeYear`) and the count. The English, Italian and Chinese
forms follow the CLDR relativeTime long forms (CLDR 48.2). Chinese has no plural, so
its words do not change with the count. `TimeAgo` uses the window's `Strings`;
`FormatRelative` uses the system's language (see `ui.SystemStrings`).

## Numbers and sizes

`ui.FormatNumber(v, decimals)` returns `v` rounded to `decimals` places, with the group
separators, the decimal point and the minus sign of the user's locale: `12,345.68` in
en-US and `12.345,68` in de-DE. It rounds as Windows does: half away from zero, on the
digits of the shortest decimal form of `v`, so `1.005` at two places is `1.01`. A value
that rounds to zero has no minus sign. A NaN is the empty string, and an infinity is `∞`
or `-∞`.

`ui.FormatCurrency(amount)` returns an amount of money in the currency of the user's
region settings, as Windows formats it: rounded to the currency's digits, with the
decimal point and group separator of amounts of money, and the symbol and the sign
where the settings put them. That is `$1,234.56` and `-$5.00` in en-US, `1.234,56 €` and
`-5,00 €` in de-DE, `¥1,235` in ja-JP, or `($5.00)` where the settings show negative
amounts in parentheses; Windows has four positions for the symbol and sixteen shapes
of a negative amount, and each is followed. `ui.CurrencySymbol()` returns the symbol and
whether it goes after the amount. Elsewhere than on Windows the currency is the US
dollar. A field for an amount of money is a `TextInput` with
`NumberFormat(NumberOptions{Currency: true})` (see [Form controls](widgets-forms.md)).

`ui.ParseNumber(text)` and `ui.ParseDate(text)` read numbers and dates written in the
user's locale, for text from outside the app such as a CSV file. `ParseNumber` takes the
locale's decimal point and group separators, or those of amounts of money, a leading
sign, and what `FormatCurrency` writes: the currency symbol is dropped, and parentheses
or a trailing minus make the number negative (`($5.00)` is -5). `ParseDate` reads a short
date as a date picker reads typed text, in the locale's order, and an ISO 8601 date such
as `2026-10-13`. Both report false for text they cannot read.

`ui.FormatBytes(n)` returns a size in bytes as Windows Explorer and Task Manager show
it, in 1024-based units with three significant digits: `512 bytes`, `1.00 KB`,
`12.3 MB`, `123 MB` and `1.23 GB`. A size of 1000 units or more is shown in the next
unit, as Windows does, so `1024000` is `0.97 MB`, and the digits are cut, not rounded, so
`1048575` is `0.99 MB`. The sizes go up to PB. The decimal point is the locale's, as in
`FormatNumber`. Unlike Windows, one byte is `1 byte`.

```go
ui.Text(ui.FormatBytes(p.ResidentBytes) + " in use")
ui.Text(ui.FormatNumber(float64(p.Handles), 0) + " handles")
```

The words are in `ui.Strings`: `Byte`, `Bytes` and `KB` to `PB`. Every built-in pack sets
them to the English words for now. `FormatBytes` uses the system's language, as
`FormatRelative` does (see `ui.SystemStrings`).
