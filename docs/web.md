# Web

A jamb app can run in a web page, in a desktop browser or on a phone. This is experimental:
message boxes, and the dialogs that save a file or pick a folder, are not there yet.

## Building an app for the web

`scripts/web/build.sh` builds an app as a page:

```
sh scripts/web/build.sh examples/hello . site/hello
python3 -m http.server -d site/hello
```

The first argument is the app's module directory, the second its package, and the third the
directory for the page: `index.html`, which loads the app (`app.wasm`) with `wasm_exec.js` and
`jamb.js`. Serve it with any static file server; one that sends `.wasm` files as
`application/wasm` lets the browser compile the app while it downloads.

A page of your own loads the same scripts, and gives `jamb.js` the app's instance before it
runs the app:

```html
<script src="wasm_exec.js"></script>
<script src="jamb.js"></script>
<script>
  const go = new Go();
  WebAssembly.instantiateStreaming(fetch("app.wasm"), go.importObject).then((result) => {
    jambHost.attach(result.instance);
    go.run(result.instance);
  });
</script>
```

`jamb.js` is the page's host script: it delivers the display's frames, and the pointer, wheel,
key and text events, to the app. The app runs without it, and says so in the console, but
then it pauses to collect memory every few frames while the pointer moves, for longer the more
memory it holds (see [Frames and memory](#frames-and-memory)).

The build uses TinyGo, which runs from its official image in docker or podman (see
`scripts/web/tinygo.sh` for its settings). `-go` before the arguments builds with Go
instead, which is quicker to build and makes a larger, slower page.

The build leaves the names of the app's functions out of `app.wasm`, where they would be 3% of
its size, and writes them to `app.names`, one `index:name` line for each function. A stack
trace of the app shows a function by its number, as `wasm-function[45]`, and the file gives
its name. The page that `build.sh` makes fetches `app.names` only when the app stops because
of an error, and shows the stack with the names; without the file it shows the numbers. Keep
the file of each build you publish, if you do not publish it with the page, to read the stack
traces that users send. `KEEP_NAMES=1 sh scripts/web/build.sh ...` keeps the names in
`app.wasm` instead.

`scripts/web/browser.sh` checks the demo in Chromium, as CI does: it draws the same frame with
WebGL 2 as on the CPU, and its text fields take typing.

An app's code does not change for the web: `app.Run` opens its window as a canvas that fills
the page, or in a `<canvas id="jamb">` when the page has one.

## What a page does

- **Window.** A page holds one window. It is as large as the page or its canvas, and it does
  not minimize, maximize, move or close itself, so a title bar the app draws shows no caption
  buttons. `Window.OpenURL` opens a new tab.
- **Phones.** A window that is the whole page covers what shows of the page, so it ends at the
  top of a phone's keyboard, and the app lays itself out again in what is left: a text field at
  the bottom of the window stays above the keyboard, and the focused field's caret scrolls back
  into view in a scroll container when the window gets shorter. It also stays out of the insets
  of a display with a notch, round corners or a home indicator (the safe area), where the
  page's background shows, in the theme's background color; the browser's own frame takes that
  color too, where it follows the page's `theme-color`. Give the page
  `<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`,
  as the page of `build.sh` has. `ctx.WindowSize()` is the size to lay out for: a phone in
  portrait is about 360 to 430 wide. A `<canvas id="jamb">` of the page's own is the page's to
  place.
- **Input.** The mouse and touchpad (clicks, double clicks, the wheel), the keyboard (keys by
  their position, and the text they type), and touch: a tap is a click, a drag scrolls with
  momentum, and a drag that starts on a slider, a split divider or another element that takes
  the drag (`CapturePointer`) moves it. A drag scrolls along one axis, which its first 8 pixels
  decide and which holds until the finger lifts: horizontally only when they go within 30° of
  horizontal, and vertically otherwise. So a page scrolled with a finger that drifts sideways
  scrolls the page, even over a table or another element that scrolls sideways inside it, and a
  deliberately sideways drag scrolls that element.
- **Long press.** A finger that rests for half a second presses long. On selectable text or in
  a text field it selects the word under it, a drag without lifting selects more words, and
  lifting opens the text's menu (Copy, Paste and the rest), below the selection, or above it
  where there is no room below. Anywhere else it opens the context menu of the element, as a
  right click does. A finger's drag over text scrolls: only a long press selects.
  The browser keeps its own shortcuts, such as reloading the page or closing the tab. On a
  Mac, iPhone or iPad, Command is Ctrl, so Command+C copies.
- **Selection handles.** A selection a finger made shows a handle at each end, as a phone's
  does: a bar with a round knob, above the start and below the end, in the selection's color.
  A finger grabs a handle within 22 pixels of it and drags that end of the selection, past the
  other end too, across the texts of a `SelectAcross` group such as a `markdown.View`, and
  scrolling a text area or a scroll container at its edge; the menu opens again when the
  finger lifts. The handles go when the selection is cleared or typed over, and when a key,
  the mouse or a finger elsewhere is pressed. A mouse's selection has none (see
  [text.md](text.md#selectable-text)).
- **Text input.** While a text field has focus, an element of the page that takes text has the
  page's focus too: a phone shows its keyboard, and input methods (IME) compose in the field and
  put their window by the caret. Which element it is depends on the browser and the field:

  | Where | Element |
  |---|---|
  | Chromium and Safari on a computer (a page whose pointer is a mouse or a trackpad), an iPhone, an iPad | An editable element (`contenteditable`, plain text only) over the field's text |
  | Android, Firefox, and a page without the host script, as a build with Go makes | A hidden textarea at the caret |
  | A `Masked` field, and a single-line field with `Autofill`, anywhere | An `<input>` over the field (see Autofill below) |

  The editable element takes the touches and clicks on the field, which reach the app as those
  on the canvas do. iOS moves the caret by where the text is on screen: the keyboard's trackpad
  (a long press of the space bar, then a drag) moves the field's caret along a line and from
  line to line. The element's text, which does not show, is laid out from the field's own
  layout: each piece in a span in the face the field draws it in (the font files the app holds,
  the Go fonts it fetched or those registered with `App.Font`, given to the page, which fetches
  nothing again), at the size the field lays its text out at; the kerning jamb applies, and the
  rounding of its advances once it adds up, as the spacing of a character; the syntax that a
  field's marks hide (`TextAreaElement.Marks`, as `markdown.EditMarks`) in spans of no width;
  a tab as a box of the width the field gives it; a character none of the field's fonts has in
  a font of one glyph as wide as the box the field draws for it; and lines that wrap at the
  field's width. So the caret lands on the character drawn under the finger, in plain text and
  in code, bold, italic, headings, links, lists, quotes and fenced code alike, and the lines
  break where the field's do: measured in WebKit and Chromium, each boundary between two
  characters is within half a pixel of the field's (`scripts/web/browser.cjs` checks it, with
  `jambEnv.JAMB_TEXT_LAYOUT = "1"`, which has the app give the element the field's carets).
  Until the page has loaded a face, its pieces are in the system font. On Android the keyboard
  composes each word, which it does most reliably in a textarea; Firefox keeps the textarea, as
  the editable element was not checked there.

  The element holds the field's text around the caret (up to about 2,000 bytes either side,
  from the start of a line) and its selection, as a phone's keyboard needs to see them: it
  corrects words, capitalizes sentences, suggests and completes words, types a period for a
  double space, expands text replacements, takes dictation, and its own cursor movement (a long
  press of the space bar on an iPhone) moves the field's caret. The browser edits it as it
  would any, and the app takes what changed in its text as an edit of the field, with undo; the
  field's text goes back to it only when the app changed it, as for a key the app handles
  itself. A key the app handles in a field, as Backspace, an arrow or Ctrl+A, draws a frame at
  once, so the element follows the field before the next key the browser types. The editable
  element is split into its spans again after an edit, keeping those whose text is as it
  should be, so that the browser's own edit stands. A `Masked` field, one with a `Format`, a
  read-only one and an element that takes text itself, such as a code editor, show the
  keyboard no text, and correct nothing: what is typed is taken from the element and removed.

  The field's `Purpose` (see [widgets-forms.md](widgets-forms.md)) gives the element its
  `autocorrect`, `autocapitalize`, `spellcheck` and `inputmode`:

  | Purpose | autocorrect | autocapitalize | spellcheck | inputmode |
  |---|---|---|---|---|
  | `PurposeText` (the default) | on | sentences | true | text |
  | `PurposeSearch` | on | sentences | true | search |
  | `PurposeName` | off | words | false | text |
  | `PurposeVerbatim`, and a `Masked` field | off | none | false | text |
  | `PurposeEmail`, `PurposeURL`, `PurposeNumber`, `PurposeDecimal`, `PurposeTel` | off | none | false | email, url, numeric, decimal, tel |

  Its Enter gives `enterkeyhint`: a new line in a `TextArea`, Go for a field with `OnSubmit` or
  a one-time code input in a form, Search for a search, and Done otherwise. A phone's keyboard
  reads these when the element takes the focus, so the element takes it again when they change
  in a tap or a key press.
- **Spell checking.** In Chromium and Safari on a computer, the editable element shows the
  browser's marks under misspelled words, where the field draws the words, and nothing else of
  its own: its caret and its selection are transparent, and its text has the least opacity
  there is, which changes no pixel by more than a level (Chromium draws no marks on text that
  is fully transparent). Only prose is checked: `PurposeText` and `PurposeSearch`. A right click
  on the field opens the browser's context menu, in place of the app's: on a misspelled word,
  Chromium selects the word, which selects it in the field, and lists its suggestions, and the
  one chosen replaces the word in the field as an edit that Undo takes back. Cut, Copy and
  Paste in the menu do what the app's keys do, and so do Undo and Redo where the browser offers
  them; Select All selects all of the field. While an input method composes, the element is
  hidden, marks and all: the browser draws a highlight of its own under the composition, which
  no style takes away, and the field draws the composition itself.

  This was measured in Chromium on Linux, where the marks fall under the misspelled words of a
  text area. A browser checks only with a dictionary: Chromium downloads one with its first
  profile, and a headless one has none, so `browser.cjs` checks the element's attributes and
  style, that it draws nothing over the field with its text and while an input method
  composes, the right click, a replacement and a composition, and not the marks. In
  Playwright's WebKit (the WebKit of Linux, with the user agent of Safari on macOS), typing
  reaches the field, the element draws no caret or selection of its own, a right click opens
  the browser's menu and not the app's, and a replacement reaches the field; its marks, an
  input method's composition, and Safari on macOS itself were not tried.

  On an iPhone or an iPad the editable element shows nothing: WebKit there draws its own caret,
  selection and selection handles over an editable element that is not fully transparent,
  which would double the field's. The keyboard corrects words as they are typed and suggests
  others above its keys, and a long press keeps opening the app's menu, which has no
  suggestions. On Android the keyboard corrects and suggests words in the same way, from the
  textarea, whose marks do not show; Firefox does not show them either.
- **Autofill.** A field's `Autofill` (see [widgets-forms.md](widgets-forms.md)) is the token of
  the HTML `autocomplete` attribute that browsers, password managers and phone keyboards fill
  fields by: `username`, `current-password`, `new-password`, `email`, `tel`, `name`, the parts
  of an address, `one-time-code`, or any other. A single-line field with one, and a `Masked`
  field, which takes `current-password` unless it is given another, take text in an `<input>`
  that lies over the field, in a `<form>` of its own that is never submitted, with the token as
  its `autocomplete` and the attributes of the field's purpose. The input of a `Masked` field
  is a password input, which a phone's keyboard learns nothing from; it holds none of the
  field's text, as the textarea did not, and what is typed, pasted or filled into it is taken
  and removed. The input of any other field holds its text as the textarea does. What the
  browser fills in reaches the field as an edit, which Undo takes back. In a field that shows
  the input none of its text, a `Masked` one or a one-time code input, a fill replaces all of
  the field's text, as a fill replaces an input's value, so a second saved password, or one
  chosen over a password half typed, leaves only itself. A fill is told from typing by its
  `input` event, which no `beforeinput` event comes before: typing, pasting, dropping and an
  input method's edits always send one first, and a `beforeinput` of `insertReplacementText`
  is taken as a fill too, as a keyboard's suggestion replaces a field's text. Chromium's own
  autofill, run through its DevTools `Autofill.trigger`, sets the value and sends plain
  `keydown`, `input` and `change` events, with no `beforeinput`. Safari's fill was not
  observed: a browser that sent a `beforeinput` of `insertText` before its fill would have the
  fill typed at the caret of a masked field, as before. A `ui.OTPInput` takes `one-time-code` and
  digits (`inputmode=numeric`), so iOS and Android offer a code that arrived by text message
  above the keyboard, and choosing it fills the boxes, replacing any code in them; a `Masked`
  one, as for a PIN, is offered none. A `TextInput` of `PurposeEmail` or `PurposeTel` given no
  `Autofill` takes `email` or `tel`, so the browser offers the user's address or number; a
  phone number filled into a field with a template keeps the digits that fit the template's
  end, leaving out a country code. Every other field leaves `autocomplete` off, and so does
  `AutofillOff`, which keeps the field's purpose and keyboard and changes nothing else. A
  `TextArea` has no `Autofill`.

  One input serves the fields in turn, so a browser or a password manager fills the field that
  has the focus: one that fills a whole sign-in form at once fills the user name when that has
  the focus, and the password when it has. As a `Masked` field's input never holds the
  password, a browser may not offer to save a password the user typed. A password manager that
  draws a button of its own into a page's fields may not find the input. `browser.cjs` checks
  the inputs' types and tokens, and that a value set as Chromium's autofill sets it reaches the
  field; the browsers' own autofill, iCloud Keychain and the text message codes of iOS and
  Android need a real device and saved data, and were not tried.
- **Clipboard.** Copying writes the system's clipboard, text or an image
  (`ctx.SetClipboardImage`), and pasting into a text field with Ctrl+V (or the browser's paste)
  reads it: its text, or else its image, such as a screenshot, which a field's `OnPasteImage`
  takes. A paste chosen in a menu, as on a phone, which has no Ctrl+V, and Ctrl+V outside a text
  field, ask the browser for the clipboard. The browser may ask the user first, with a prompt
  or a Paste button of its own, and the paste arrives when it answers; if it refuses, what is
  pasted is what was last copied in the app. So `ctx.Clipboard()` in a click's handler of your
  own finds the clipboard empty, and the paste arrives later as a press of Ctrl+V, with the
  clipboard to read: paste in the handler of that key. A page that is not served over HTTPS (or
  from localhost) has no system clipboard, and keeps one of its own. The browser decodes a pasted image, at most
  8192 pixels on a side and 32 million in all; a larger one is scaled down.
- **Files.** `Window.OpenFiles` opens the browser's file picker, with the extensions of its
  `Filters`. A page has no file system, so the chosen files have no paths: `FileResult.Paths`
  is empty, and `FileResult.Files` holds each file's name and its contents, which
  `File.Read` returns. Code that reads `Files` works on every platform, where `Read` reads the
  file at its path. The browser shows the picker only from a click, a tap or a key press, and
  each file is read whole into the app's memory. `SaveFile` and `PickFolder` answer as
  canceled.
- **Settings.** The page follows the system's dark mode, reduced motion and forced colors.
- **Drawing.** WebGL 2 draws the frames, with the shaders of the other GPU renderers. A browser
  without WebGL 2 draws them on the CPU, as `JAMB_RENDERER=cpu` asks for; a page has no
  environment, so it sets `window.jambEnv = {JAMB_RENDERER: "cpu"}` before it loads the app.
  When the browser takes the GPU away (a GPU reset, or too many pages using it), the app
  draws again once the browser gives it back, keeping its state.
- **Fonts.** The Go fonts and the fonts the app registers with `App.Font`. The Go fonts are not
  compiled into the app, where the nine faces would add 315 KB: the page fetches them from the
  `fonts` directory that `build.sh` writes next to `app.wasm`, as web pages fetch their fonts,
  and the browser caches them. The page fetches Go Regular while the app downloads, and draws
  its first frame once it is there; each other face (medium, bold, mono, the italics) is
  fetched the first time text uses it, and that text is drawn in the nearest face that is
  there until it arrives. `window.jambEnv = {JAMB_FONTS: "https://cdn.example.com/fonts/"}`
  fetches the fonts from elsewhere. The `jamb_embedfonts` build tag compiles them in instead,
  for an app that cannot serve files.
- **Frames** are paced by the browser's display frames, so a page in a background tab draws
  nothing.
- **Panics** end the app, and the page says so, with the error and the top of its stack:
  `recover` does not catch a panic in a TinyGo build.

## Frames and memory

TinyGo's collector stops the app while it collects, for a time in proportion to the app's
memory: about half a millisecond for a small app, and 40 ms for one that holds 100 MB. It
collects when the app runs out of free memory, and also whenever the app has made 32
references to JavaScript values, which every call from the page into Go through `syscall/js`
does. So jamb keeps both low on a page:

- `jamb.js` delivers frames and input by calling functions that the app exports, with numbers,
  which makes no references, and passes strings, such as the textarea's text, through a buffer
  of the app's memory, both ways. Moving the pointer, scrolling, typing and animating collect
  nothing. A page must load the `jamb.js` of the same jamb version as the app: the app checks
  the script's version, and listens for itself, more slowly, when it does not match.
- Events that are rare still arrive through `syscall/js`: the focus, resizing, pasting, and a
  change of the page's settings.
- Your own code's calls of `syscall/js` count too: a value read each frame collects every few
  frames. Keep the JavaScript values you use, rather than reading them again.
- An app's memory does not shrink, and collections take longer as it grows, so data that an
  app builds once and keeps (a table of 100,000 rows) costs time in every later collection.

A build with Go (`build.sh -go`) uses Go's collector, which does not count references, and
listens for itself.

## Not there yet

Message boxes, saving a file, picking a folder, files dropped on the page, second windows and pinch
zoom.
