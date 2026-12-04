### Added

- `TextInput.Autofill` says what a browser, a password manager or a phone's keyboard may fill a field
  with on the web, as an HTML `autocomplete` token: `ui.AutofillUsername`, `AutofillCurrentPassword`,
  `AutofillNewPassword`, `AutofillEmail`, `AutofillTel`, `AutofillName`, the parts of an address,
  `AutofillOneTimeCode`, or any other. Such a field, and a `Masked` one, takes text in an `<input>` with
  the token, and what the browser fills in replaces the field's text as an edit that Undo takes back.
  `AutofillOff` turns the browser's filling off and leaves the field's purpose as it is. A `Masked`
  field is `AutofillCurrentPassword` unless given another, a `TextInput` of `PurposeEmail` or
  `PurposeTel` is `AutofillEmail` or `AutofillTel`, and an `OTPInput` is `AutofillOneTimeCode`, so iOS
  and Android offer a code that arrived by text message. A phone number filled into a field with a
  template keeps the digits that fit it, without the country code. Desktop windows ignore it. See
  [web.md](docs/web.md).
- `ui.PurposeName`, for a name or an address: a phone's keyboard capitalizes each word and corrects
  nothing.
- On the web, Chromium and Safari on a computer mark misspelled words in prose fields, and a right
  click on a field opens the browser's context menu, with the suggestions for a misspelled word. A text
  field there takes text in the editable element over the field that iOS has.

### Fixed

- On a phone's browser, an `OTPInput` shows the keyboard, with digits. It had none.
- On a phone's browser, a `Masked` field types into a password input, from which the keyboard learns
  nothing.
- When the window gets shorter, as a page does when a phone's keyboard comes up, the focused field's
  caret scrolls back into view in its scroll container.
- On the web, a key typed right after one the app handled in a text field, as End, Ctrl+A or Enter, no
  longer goes where the caret was before that key.
- The caret at the start of a line of a text area, as in an empty chat composer, is drawn whole. Half of
  it lay outside the area's clip, and where the area's edge fell between pixels, as in a centered column
  at 100% or 125%, none of it showed, on the web and in desktop windows.
