// browser.cjs checks a page that build.sh made, in Chromium (see browser.sh):
//
//   - the app draws with WebGL 2, and its frame matches the CPU renderer's,
//     which the page asks for with jambEnv (see web.Getenv), within a small
//     tolerance for rounding;
//   - the page's host script delivers the app's frames and input;
//   - on a computer, a click in a text field gives the editable element over
//     it the focus, typing there reaches the field, and the field's caret
//     blinks; the element shows the browser's marks of misspelled words and
//     nothing else, a right click on it opens the browser's own context menu,
//     whose replacement of a word reaches the field, and whose Copy copies the
//     field's selection (see editable);
//   - on Android (its user agent, with touch), the textarea holds the field's
//     text and caret, so a phone's keyboard can correct and complete words:
//     the edits it makes there, as iOS Safari sends them, and an input
//     method's composition, reach the field, and the app's own edits and
//     caret come back to the textarea;
//   - the caret blinks in an empty chat composer, a borderless text area
//     between pixels, after the click and after a character typed and
//     deleted, on a computer, on Android and on an iPhone (see composerCaret);
//   - fields that a browser fills take text in an input with their
//     autocomplete token: a user name, which the browser's fill reaches as an
//     edit that Undo takes back, a password, whose input stays empty, and a
//     one-time code (see autofill);
//   - on an iPhone (its user agent), an editable element lies over the focused
//     field and lays its text out as the field does: in the page of fields
//     (internal/webcheck/fields), each case of overlayCases is typed into a
//     field, and the element is scanned as iOS's keyboard trackpad hit-tests
//     it, along each line, against where the field puts its caret at every
//     character boundary, which the page asks the app for
//     (jambEnv.JAMB_TEXT_LAYOUT).
//
// Usage: node browser.cjs DIR X Y FIELDS, where DIR is the page and X, Y is a
// point of a text field in its first view, in CSS pixels of a 1280×800 page,
// and FIELDS is the page of fields.
"use strict";

const http = require("http");
const fs = require("fs");
const path = require("path");
const { chromium } = require("playwright");

const [dir, fieldX, fieldY, fieldsDir] = [process.argv[2], Number(process.argv[3]), Number(process.argv[4]), process.argv[5]];
const types = { ".html": "text/html", ".js": "text/javascript", ".wasm": "application/wasm" };

// The largest difference allowed between the renderers, per channel, and how
// many pixels may differ by more than 2.
const maxDelta = 8;
const maxOff = 0.001;

function serve(root = dir) {
  const server = http.createServer((req, res) => {
    const name = path.join(root, decodeURIComponent(new URL(req.url, "http://x").pathname));
    const file = name.endsWith(path.sep) ? path.join(name, "index.html") : name;
    fs.readFile(file, (err, data) => {
      if (err) {
        res.writeHead(404).end();
        return;
      }
      res.writeHead(200, { "Content-Type": types[path.extname(file)] || "application/octet-stream" }).end(data);
    });
  });
  return new Promise((resolve) => server.listen(0, "127.0.0.1", () => resolve(server)));
}

// load opens the page, with the CPU renderer when cpu is set, in a browser of
// the options opts, and returns it once the app has drawn and the page is
// still.
async function load(browser, url, cpu, opts = {}) {
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1, ...opts });
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  if (cpu) await page.addInitScript(() => { window.jambEnv = { JAMB_RENDERER: "cpu" }; });
  await page.goto(url);
  await page.waitForSelector("canvas", { timeout: 60000 });
  await page.waitForTimeout(2000); // the first frames, and the fonts' glyphs
  if (errors.length) throw new Error("the page reported errors:\n" + errors.join("\n"));
  return page;
}

// compare returns the largest channel difference of two PNG screenshots and the
// share of pixels that differ by more than 2, decoded in the page.
function compare(page, a, b) {
  return page.evaluate(async ([a, b]) => {
    const decode = async (b64) => {
      const img = await createImageBitmap(await (await fetch("data:image/png;base64," + b64)).blob());
      const c = new OffscreenCanvas(img.width, img.height);
      const ctx = c.getContext("2d");
      ctx.drawImage(img, 0, 0);
      return ctx.getImageData(0, 0, img.width, img.height).data;
    };
    const [pa, pb] = [await decode(a), await decode(b)];
    if (pa.length !== pb.length) return { max: 255, off: 1 };
    let max = 0, off = 0;
    for (let i = 0; i < pa.length; i += 4) {
      let d = 0;
      for (let k = 0; k < 3; k++) d = Math.max(d, Math.abs(pa[i + k] - pb[i + k]));
      max = Math.max(max, d);
      if (d > 2) off++;
    }
    return { max, off: off / (pa.length / 4) };
  }, [a.toString("base64"), b.toString("base64")]);
}

// cdp returns a DevTools session of the page, for an input method's
// composition, which Playwright's keyboard does not make.
const cdp = (page) => page.context().newCDPSession(page);

// mirrors checks the focused field's textarea after "jamb" was typed in it,
// and reports whether it passed.
async function mirrors(page, sessionPromise) {
  const session = await sessionPromise;
  await page.evaluate(() => {
    // Count the writes of the app's text to the textarea.
    const host = globalThis.jambHost, set = host.setText;
    globalThis.jambWrites = 0;
    host.setText = function (n, start, end, backward, value) {
      const area = document.activeElement, before = area.value;
      set.call(this, n, start, end, backward, value);
      if (area.value !== before) globalThis.jambWrites++;
    };
  });
  // iosEdit replaces the last back characters of the textarea's text with
  // text, as iOS Safari does for a correction, a double space or a
  // suggestion: a beforeinput event, the edit, and an input event.
  const iosEdit = (back, text, inputType) => page.evaluate(([back, text, inputType]) => {
    const a = document.activeElement, e = a.value.length, s = e - back;
    const opts = { inputType, data: text, bubbles: true, cancelable: true };
    if (!a.dispatchEvent(new InputEvent("beforeinput", opts))) return;
    a.value = a.value.slice(0, s) + text;
    a.setSelectionRange(s + text.length, s + text.length);
    a.dispatchEvent(new InputEvent("input", opts));
  }, [back, text, inputType]);
  const state = () => page.evaluate(() => {
    const a = document.activeElement;
    return { tag: a.tagName, value: a.value, caret: a.selectionEnd, writes: globalThis.jambWrites,
      autocorrect: a.getAttribute("autocorrect"), autocapitalize: a.getAttribute("autocapitalize") };
  });
  let ok = true;
  const expect = async (what, value, writes) => {
    await page.waitForTimeout(150);
    const st = await state();
    const pass = st.tag === "TEXTAREA" && st.value === value && st.caret === value.length && st.writes === writes;
    console.log(`${pass ? "ok" : "FAIL"}: ${what}: the textarea holds ${JSON.stringify(st.value)}, caret ${st.caret}, ` +
      `${st.writes} writes${pass ? "" : `; want ${JSON.stringify(value)}, caret at its end, ${writes} writes`}`);
    ok = ok && pass;
  };
  const st = await state();
  console.log("textarea attributes:", st.autocorrect, st.autocapitalize);
  if (st.autocorrect !== "on" || st.autocapitalize !== "sentences") {
    console.log("FAIL: the textarea of a prose field does not correct and capitalize");
    ok = false;
  }
  await expect("typed on the keyboard", "jamb", 0);
  await page.keyboard.type(" teh");
  await iosEdit(3, "the", "insertReplacementText");
  await expect("an autocorrection", "jamb the", 0);
  await page.keyboard.type(" ");
  await iosEdit(1, ". ", "insertText");
  await expect("a double space's period", "jamb the. ", 0);
  await iosEdit(0, "Wor", "insertText");
  await iosEdit(3, "World ", "insertReplacementText");
  await expect("a suggestion that completes a word", "jamb the. World ", 0);
  await iosEdit(6, "", "deleteWordBackward");
  await expect("a word deleted", "jamb the. ", 0);
  // Backspace on a keyboard is the app's: the field changes, and the textarea
  // follows it.
  await page.keyboard.press("Backspace");
  await expect("Backspace, which the app handles", "jamb the.", 1);
  // The keyboard's cursor movement moves the field's caret: Backspace there
  // deletes the character before it.
  await page.evaluate(() => {
    document.activeElement.setSelectionRange(4, 4);
    document.dispatchEvent(new Event("selectionchange"));
  });
  await page.keyboard.press("Backspace");
  await page.keyboard.press("End");
  await expect("the caret moved by the keyboard", "jam the.", 2);
  // An input method's composition.
  await session.send("Input.imeSetComposition", { text: "n", selectionStart: 1, selectionEnd: 1 });
  await session.send("Input.imeSetComposition", { text: "ni", selectionStart: 2, selectionEnd: 2 });
  await session.send("Input.insertText", { text: "你" });
  await expect("a composition", "jam the.你", 2);
  return ok;
}

// overlayCases are the texts typed into the fields of the page of fields, by
// the fields they go in (0 a text input, 1 a text area, 2 one with Markdown's
// marks, 3 one with text of 18 pixels), whose layout in the editable element
// is compared with the field's: plain text, which drifts from go-text's
// rounding of advances; tabs; characters no font of the page has, which the
// field draws as boxes; lines that wrap; paragraphs; and Markdown, whose code
// is monospace, whose syntax hides away from the caret, and whose headings
// are bold.
const overlayCases = [
  [[0, 1, 3], "The quick brown fox jumps over the lazy dog. To wove fox."],
  [[0, 1], "a\tb\tc  two  spaces\tend"],
  [[1], "Thanks 😀 that works 👍🏽 ok 🇺🇸 done 日本語のテキスト"],
  [[1, 3], "When the session expires the client retries the request once with a fresh token, and if that fails it signs the user out and shows why."],
  [[1], "first line\nsecond line is a bit longer than the first one\n\nafter a blank line"],
  [[2], "Use `ctx.Done()` and **bold** then *italic* and ~~gone~~ plain [link](https://x.y) end"],
  [[2], "# A heading line\n## Smaller heading\nplain after"],
  [[2], "```go\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n```\nafter the fence"],
  [[2], "- item one\n- item **two** here\n> quoted *text* here"],
  [[2], "A long paragraph with `inline code` and **bold words** and *italic ones* that wraps over several lines, with a [link](https://example.com) and `code` at the end."],
];

// overlayMax is the largest difference allowed, in CSS pixels, between where
// the element puts the boundary between two characters, the point at which
// caretPositionFromPoint goes from the one's offset to the other's, and the
// middle of the field's two carets there. The scan steps by a quarter pixel.
const overlayMax = 0.5;

// overlayScan scans the focused editable element along each line of the
// field's carets (from its data-jamb-carets) and returns the largest
// difference from them, where, and how many boundaries the element has on
// another line than the field.
function overlayScan() {
  const a = document.activeElement, st = a.style, saved = [st.height, st.width];
  const raw = a.getAttribute("data-jamb-carets");
  if (!raw) return null;
  const r0 = a.getBoundingClientRect();
  st.height = st.width = "3000px"; // the scan reaches lines out of the field's view
  const r = a.getBoundingClientRect();
  const off = (node, o) => {
    if (!a.contains(node)) return -1;
    const g = document.createRange();
    g.selectNodeContents(a);
    g.setEnd(node, o);
    return g.toString().length;
  };
  const lines = new Map();
  for (const t of raw.split(",")) {
    const [o, x, y] = t.split(" ").map(Number);
    const k = (r0.top + y).toFixed(2);
    if (!lines.has(k)) lines.set(k, []);
    lines.get(k).push([o, r0.left + x]);
  }
  const keys = [...lines.keys()].sort((p, q) => p - q);
  const lineOf = new Map();
  keys.forEach((k, i) => { for (const [o] of lines.get(k)) lineOf.set(o, i); });
  let worst = 0, where = "", moved = 0;
  keys.forEach((k, li) => {
    const cs = lines.get(k), xs = new Map(cs);
    const lo = Math.min(...cs.map((c) => c[1])) - 4, hi = Math.max(...cs.map((c) => c[1])) + 4;
    let prev = null;
    const runs = [];
    for (let x = lo; x <= hi; x += 0.25) {
      const cp = document.caretPositionFromPoint(x, Number(k));
      const o = cp ? off(cp.offsetNode, cp.offset) : -1;
      if (o !== prev) {
        runs.push([x, o]);
        prev = o;
      }
    }
    for (let i = 1; i < runs.length; i++) {
      const [xb, b] = runs[i], p = runs[i - 1][1];
      if (p < 0 || b <= p) continue;
      if (!xs.has(p) || !xs.has(b)) {
        // The offset of a soft wrap is on the end of one line and the start of the next.
        const lp = lineOf.get(p), lb = lineOf.get(b);
        if (!((lp === li || lp === li - 1) && (lb === li || lb === li + 1))) moved++;
        continue;
      }
      if (Math.abs(xs.get(p) - xs.get(b)) < 0.01) continue; // text of no width between, as hidden syntax
      const d = Math.abs(xb - (xs.get(p) + xs.get(b)) / 2);
      if (d > worst) {
        worst = d;
        where = `line ${li + 1}, between the offsets ${p} and ${b}`;
      }
    }
  });
  st.height = saved[0];
  st.width = saved[1];
  const g = document.createRange();
  g.selectNodeContents(a);
  return { worst, where, moved, text: g.toString() };
}

// overlay opens the page of fields as an iPhone's browser, types each case of
// overlayCases into its fields, and checks that the editable element over the
// field lays it out as the field does (see overlayScan). It reports whether
// every case passed.
async function overlay(browser, url) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, hasTouch: true,
    isMobile: true, userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1" });
  await ctx.addInitScript(() => { window.jambEnv = Object.assign(window.jambEnv || {}, { JAMB_TEXT_LAYOUT: "1" }); });
  const page = await ctx.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.goto(url);
  await page.waitForSelector("canvas", { timeout: 60000 });
  await page.waitForTimeout(2000);
  let ok = true;
  for (const [fields, text] of overlayCases) {
    for (const f of fields) {
      await page.touchscreen.tap(250, 16 + f * 120 + 12);
      await page.waitForTimeout(300);
      await page.evaluate(() => getSelection().selectAllChildren(document.activeElement));
      const lines = text.split("\n");
      for (let i = 0; i < lines.length; i++) {
        if (i) {
          await page.keyboard.press("Enter");
          await page.waitForTimeout(150);
        }
        if (lines[i]) await page.keyboard.insertText(lines[i]);
        else if (i === 0) await page.keyboard.press("Backspace");
      }
      // Selecting all of the field is the browser's change of the element's
      // selection, after which the element keeps its text where it is for
      // half a second (see browserSelSettle), as during the keyboard's trackpad.
      await page.waitForTimeout(700);
      await page.evaluate(() => document.fonts.ready);
      const r = await page.evaluate(overlayScan);
      const pass = r && r.worst <= overlayMax && r.moved === 0 && r.text === text;
      ok = ok && pass;
      const name = JSON.stringify(text.length > 40 ? text.slice(0, 40) + "…" : text);
      if (!r) console.log(`FAIL: field ${f}, ${name}: the element is not laid out from the field (no data-jamb-carets)`);
      else console.log(`${pass ? "ok" : "FAIL"}: field ${f}, ${name}: boundaries within ${r.worst.toFixed(2)} px` +
        (r.worst > overlayMax ? ` (${r.where})` : "") + (r.moved ? `, ${r.moved} on another line` : "") +
        (r.text !== text ? `, and the field holds ${JSON.stringify(r.text)}` : ""));
    }
  }
  // With the editable element focused, as on an iPhone, the caret blinks
  // again when the page is shown again, as with the textarea.
  await page.touchscreen.tap(250, 16 + 120 + 12);
  await page.waitForTimeout(300);
  const focused = await page.evaluate(() => document.activeElement.getAttribute("contenteditable"));
  if (focused !== "plaintext-only") {
    console.log("FAIL: on an iPhone the focused text field's element is not the editable element");
    ok = false;
  }
  if (!(await blinksAgain(page, { x: 16, y: 136, width: 340, height: 100 }, "the editable element's field"))) ok = false;
  // A field that a browser fills takes text in an input, there too.
  await page.touchscreen.tap(250, 16 + 4 * 120 + 12);
  await page.waitForTimeout(300);
  const user = await page.evaluate(() => [document.activeElement.tagName, document.activeElement.getAttribute("autocomplete")]);
  console.log("on an iPhone, the user name's element:", user.join(" "));
  if (user[0] !== "INPUT" || user[1] !== "username") {
    console.log("FAIL: on an iPhone a field that a browser fills does not take text in an input");
    ok = false;
  }
  if (errors.length) {
    console.log("FAIL: the page of fields reported errors:\n" + errors.join("\n"));
    ok = false;
  }
  await ctx.close();
  return ok;
}

// text returns the text of the focused element that takes text input.
const focusedText = () => {
  const a = document.activeElement;
  if (a.value !== undefined) return a.value;
  const r = document.createRange();
  r.selectNodeContents(a);
  return r.toString();
};

// editable checks the editable element that lies over the focused field on a
// computer, after "jamb" was typed in it, at x, y, and reports whether it
// passed: it checks words for spelling, shows the browser's marks of them and
// not its text, caret or selection; a right click on it opens the browser's
// menu and not the app's; a replacement the menu makes reaches the field; and
// the menu's Copy copies the field's selection.
async function editable(page, x, y) {
  let ok = true;
  const fail = (what) => {
    console.log("FAIL: " + what);
    ok = false;
  };
  const st = await page.evaluate(() => {
    const a = document.activeElement, cs = getComputedStyle(a), sel = getComputedStyle(a, "::selection");
    const alpha = (c) => {
      const m = /rgba?\(([^)]*)\)/.exec(c);
      const p = m ? m[1].split(",").map(Number) : [];
      return p.length === 4 ? p[3] : 1;
    };
    return { editable: a.getAttribute("contenteditable"), spellcheck: a.getAttribute("spellcheck"),
      autocomplete: a.getAttribute("autocomplete"), opacity: cs.opacity, color: alpha(cs.color),
      caret: alpha(cs.caretColor), selection: alpha(sel.backgroundColor), selectionText: alpha(sel.color) };
  });
  console.log("editable element:", JSON.stringify(st));
  if (st.editable !== "plaintext-only") fail("on a computer the focused text field's element is not the editable element");
  if (st.spellcheck !== "true" || st.autocomplete !== "off") fail("the editable element of a prose field does not check spelling");
  if (st.opacity !== "1" || st.color > 0.01 || st.caret !== 0 || st.selection !== 0 || st.selectionText !== 0) {
    fail("the editable element does not show the browser's marks alone");
  }
  // A right click opens the browser's menu: the element's contextmenu event
  // is not prevented, and the app opens no menu of its own below the field.
  await page.evaluate(() => {
    globalThis.jambMenu = null;
    document.addEventListener("contextmenu", (e) => { globalThis.jambMenu = e.defaultPrevented; }, { once: true });
  });
  const below = { x: x - 40, y: y + 24, width: 220, height: 160 };
  const before = await page.screenshot({ clip: below });
  await page.mouse.click(x, y, { button: "right" });
  await page.waitForTimeout(400);
  const menu = await page.evaluate(() => [globalThis.jambMenu, document.activeElement.getAttribute("contenteditable")]);
  const after = await page.screenshot({ clip: below });
  console.log("right click on the field: menu prevented", menu[0], ", the app's menu drawn", !before.equals(after));
  if (menu[0] !== false || menu[1] !== "plaintext-only") fail("a right click on the field does not open the browser's menu");
  if (!before.equals(after)) fail("a right click on the field opens the app's menu too");
  // The menu's replacement of a misspelled word, as Chromium makes it: the word
  // selected, and replaced.
  await page.evaluate(() => {
    const a = document.activeElement, w = document.createTreeWalker(a, NodeFilter.SHOW_TEXT);
    const n = w.nextNode();
    getSelection().setBaseAndExtent(n, 0, n, 4);
    document.execCommand("insertText", false, "jam");
  });
  await page.waitForTimeout(200);
  const replaced = await page.evaluate(focusedText);
  console.log("a word the browser's menu replaced:", JSON.stringify(replaced));
  if (replaced !== "jam") fail("the browser's replacement of a word does not reach the field");
  // The menu's Copy: the app copies the field's selection.
  await page.keyboard.press("Control+A");
  await page.waitForTimeout(100);
  await page.evaluate(() => document.activeElement.dispatchEvent(new ClipboardEvent("copy", { bubbles: true, cancelable: true })));
  await page.waitForTimeout(200);
  const copied = await page.evaluate(() => navigator.clipboard.readText().catch((e) => "error: " + e));
  console.log("the browser's menu copied:", JSON.stringify(copied));
  if (copied !== "jam") fail("the browser's menu's Copy does not copy the field's selection");
  // The caret goes back where the blink is checked (see main).
  await page.keyboard.press("End");
  await page.keyboard.type(" the.");

  // The element draws nothing of its own over the field: with the canvas
  // hidden, the page is the same with the element clipped away and without,
  // with its text and while an input method composes in it.
  const field = { x: x - 100, y: y - 16, width: 240, height: 32 };
  const ownDrawing = async (what) => {
    const shot = async (clip) => {
      await page.evaluate((c) => {
        document.querySelector("canvas").style.visibility = "hidden";
        document.activeElement.style.clipPath = c;
      }, clip);
      await page.waitForTimeout(50);
      return page.screenshot({ clip: field });
    };
    const hidden = await shot("inset(50%)"), shown = await shot("");
    await page.evaluate(() => { document.querySelector("canvas").style.visibility = ""; });
    const { max } = await compare(page, hidden, shown);
    console.log(`the editable element draws, ${what}: largest difference ${max}`);
    if (max > 2) {
      fs.writeFileSync("element-hidden.png", hidden);
      fs.writeFileSync("element-shown.png", shown);
      fail(`the editable element draws over the field ${what} (see element-hidden.png and element-shown.png)`);
    }
  };
  await ownDrawing("with its text");
  // An input method's composition, committed: the field and the element end
  // with its text, which Copy of all of the field reads.
  const session = await cdp(page);
  await session.send("Input.imeSetComposition", { text: "n", selectionStart: 1, selectionEnd: 1 });
  await session.send("Input.imeSetComposition", { text: "ni", selectionStart: 2, selectionEnd: 2 });
  await page.waitForTimeout(200);
  await ownDrawing("while an input method composes");
  await session.send("Input.insertText", { text: "你" });
  await page.waitForTimeout(300);
  const composed = await page.evaluate(focusedText);
  await page.keyboard.press("Control+A");
  await page.waitForTimeout(100);
  await page.evaluate(() => document.activeElement.dispatchEvent(new ClipboardEvent("copy", { bubbles: true, cancelable: true })));
  await page.waitForTimeout(200);
  const field2 = await page.evaluate(() => navigator.clipboard.readText().catch((e) => "error: " + e));
  console.log(`a composition on the editable element: the element holds ${JSON.stringify(composed)}, the field ${JSON.stringify(field2)}`);
  if (composed !== "jam the.你" || field2 !== "jam the.你") fail("a composition on the editable element does not end with its text");
  await page.keyboard.press("End");
  return ok;
}

// autofill opens the page of fields on a computer, and checks the fields that a
// browser fills (4 a user name, 5 a password, 6 a one-time code, 7 an email
// address, by its purpose alone): each takes
// text in an input in a form, with its autocomplete token, and what the
// browser fills in reaches the field. It reports whether all passed.
async function autofill(browser, url) {
  const page = await load(browser, url, false, { viewport: { width: 600, height: 1000 } });
  let ok = true;
  const fail = (what) => {
    console.log("FAIL: " + what);
    ok = false;
  };
  const state = () => page.evaluate(() => {
    const a = document.activeElement;
    return { tag: a.tagName, type: a.getAttribute("type"), autocomplete: a.getAttribute("autocomplete"),
      autocapitalize: a.getAttribute("autocapitalize"), inputmode: a.getAttribute("inputmode"), form: Boolean(a.form),
      value: a.value };
  });
  // fill sets the input's value as a browser's autofill does, with an input event.
  const fill = (s) => page.evaluate((s) => {
    const a = document.activeElement;
    a.value = s;
    a.setSelectionRange(s.length, s.length);
    a.dispatchEvent(new Event("input", { bubbles: true }));
  }, s);
  const box = (f) => ({ x: 16, y: 16 + f * 120, width: 340, height: 48 });
  const check = (what, st, want) => {
    const pass = Object.entries(want).every(([k, v]) => st[k] === v);
    console.log(`${pass ? "ok" : "FAIL"}: ${what}: ${JSON.stringify(st)}`);
    ok = ok && pass;
  };

  // The element a field leaves takes no clicks: after the text area and the
  // password, a right click where the text area is reaches the app, which
  // prevents the browser's menu; after the password and the text area, the
  // password's input takes no clicks.
  const pointers = () => page.evaluate(() => [getComputedStyle(document.querySelector("[data-jamb-text]")).pointerEvents,
    getComputedStyle(document.querySelector("form input")).pointerEvents, document.activeElement.tagName]);
  await page.mouse.click(200, 16 + 120 + 40);
  await page.waitForTimeout(300);
  await page.keyboard.type("ab");
  await page.mouse.click(200, 16 + 5 * 120 + 12);
  await page.waitForTimeout(300);
  let pe = await pointers();
  await page.evaluate(() => {
    globalThis.jambMenu = null;
    document.addEventListener("contextmenu", (e) => { globalThis.jambMenu = [e.defaultPrevented, e.target.tagName]; }, { once: true });
  });
  await page.mouse.click(200, 16 + 120 + 40, { button: "right" });
  await page.waitForTimeout(300);
  const menu = await page.evaluate(() => globalThis.jambMenu);
  console.log(`text area, then password: the editable element takes pointer events ${pe[0]}, focus on ${pe[2]}; ` +
    `a right click on the text area: prevented ${menu && menu[0]}, on ${menu && menu[1]}`);
  if (pe[0] !== "none" || pe[2] !== "INPUT") fail("the editable element left lies over the text area, taking clicks");
  if (!menu || menu[0] !== true || menu[1] !== "CANVAS") fail("a right click on the text area does not reach the app");
  await page.keyboard.press("Escape"); // the app's menu
  await page.waitForTimeout(200);
  await page.mouse.click(200, 16 + 5 * 120 + 12);
  await page.waitForTimeout(300);
  await page.mouse.click(200, 16 + 120 + 40);
  await page.waitForTimeout(300);
  pe = await pointers();
  console.log(`password, then text area: the input takes pointer events ${pe[1]}, focus on ${pe[2]}`);
  if (pe[1] !== "none" || pe[2] !== "DIV") fail("the input left lies over the password, taking clicks");

  await page.mouse.click(200, 16 + 4 * 120 + 12);
  await page.waitForTimeout(300);
  check("a user name's input", await state(), { tag: "INPUT", type: "text", autocomplete: "username", autocapitalize: "none", form: true });
  let shot = await page.screenshot({ clip: box(4) });
  await fill("jamb.user");
  await page.waitForTimeout(200);
  let st = await state();
  if (st.value !== "jamb.user" || shot.equals(await page.screenshot({ clip: box(4) }))) {
    fail(`the browser's fill of the user name does not reach the field (the input holds ${JSON.stringify(st.value)})`);
  }
  await page.keyboard.press("Control+Z");
  await page.waitForTimeout(200);
  st = await state();
  console.log("after Undo, the user name's input holds", JSON.stringify(st.value));
  if (st.value !== "") fail("Undo does not take back the browser's fill");

  await page.mouse.click(200, 16 + 5 * 120 + 12);
  await page.waitForTimeout(300);
  check("a password's input", await state(), { tag: "INPUT", type: "password", autocomplete: "current-password", form: true, value: "" });
  shot = await page.screenshot({ clip: box(5) });
  await page.keyboard.type("half");
  await fill("hunter2");
  await page.waitForTimeout(200);
  st = await state();
  if (st.value !== "" || shot.equals(await page.screenshot({ clip: box(5) }))) {
    fail(`the browser's fill of the password does not reach the field, or stays in the input (${JSON.stringify(st.value)})`);
  }
  // A second fill replaces the first, and what was typed before it: the field
  // shows as many dots as after the one fill of as long a password.
  shot = await page.screenshot({ clip: box(5) });
  await fill("correct");
  await page.waitForTimeout(200);
  const again = await page.screenshot({ clip: box(5) });
  console.log("a second fill of the password replaces the first:", shot.equals(again));
  if (!shot.equals(again)) {
    fs.writeFileSync("fill-once.png", shot);
    fs.writeFileSync("fill-twice.png", again);
    fail("a second fill of the password does not replace the field's text (see fill-once.png and fill-twice.png)");
  }
  shot = await page.screenshot({ clip: box(5) });
  await page.evaluate(() => {
    const dt = new DataTransfer();
    dt.setData("text/plain", "more");
    document.activeElement.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
  });
  await page.waitForTimeout(200);
  if (shot.equals(await page.screenshot({ clip: box(5) }))) fail("a paste into the password does not reach the field");

  await page.mouse.click(40, 16 + 6 * 120 + 22);
  await page.waitForTimeout(300);
  check("a one-time code's input", await state(),
    { tag: "INPUT", type: "text", autocomplete: "one-time-code", inputmode: "numeric", form: true });
  shot = await page.screenshot({ clip: box(6) });
  await fill("123456");
  await page.waitForTimeout(200);
  st = await state();
  if (st.value !== "" || shot.equals(await page.screenshot({ clip: box(6) }))) {
    fail("the code a phone's keyboard fills in does not reach the one-time code input");
  }

  await page.mouse.click(200, 16 + 7 * 120 + 12);
  await page.waitForTimeout(300);
  check("an email address's input", await state(),
    { tag: "INPUT", type: "text", autocomplete: "email", inputmode: "email", autocapitalize: "none", form: true });
  await page.close();
  return ok;
}

// composerCaret checks the caret of the chat composer of the page of fields
// (8: a borderless text area with a placeholder, whose left edge falls between
// pixels), as a computer, on Android and on an iPhone: it blinks in the empty
// composer after the click, after typing a character, and after deleting it.
// A caret centered on the start of the line, half outside the area's clip,
// had no pixel left there. It reports whether all passed.
async function composerCaret(browser, url) {
  const agents = {
    computer: {},
    Android: { hasTouch: true, userAgent: "Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) " +
      "Chrome/140.0.0.0 Mobile Safari/537.36" },
    iPhone: { hasTouch: true, isMobile: true, userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) " +
      "AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1" },
  };
  let ok = true;
  const y = 16 + 8 * 120, clip = { x: 10, y: y - 4, width: 350, height: 56 };
  for (const [name, opts] of Object.entries(agents)) {
    const page = await load(browser, url, false, { viewport: { width: 380, height: 1040 }, ...opts });
    if (opts.hasTouch) await page.touchscreen.tap(150, y + 22);
    else await page.mouse.click(150, y + 22);
    await page.waitForTimeout(300);
    const blinks = async () => {
      const first = await page.screenshot({ clip });
      for (let i = 0; i < 8; i++) {
        await page.waitForTimeout(150);
        if (!first.equals(await page.screenshot({ clip }))) return true;
      }
      return false;
    };
    const steps = [["empty", await blinks()]];
    await page.keyboard.type("a");
    await page.waitForTimeout(200);
    steps.push(["after a character", await blinks()]);
    await page.keyboard.press("Backspace");
    await page.waitForTimeout(200);
    steps.push(["empty again", await blinks()]);
    const pass = steps.every(([, b]) => b);
    console.log(`${pass ? "ok" : "FAIL"}: the caret of the empty composer blinks, on ${name}: ` +
      steps.map(([what, b]) => `${what} ${b}`).join(", "));
    ok = ok && pass;
    await page.context().close();
  }
  return ok;
}

// blinksAgain reports whether the caret of the focused field, in clip of the
// page, blinks again when the page is shown again, as when a phone comes back
// to the browser, though it had stopped blinking after 15 seconds without
// input (caretBlinkStop in ui/editor.go). A headless page is never hidden, so
// its visibility is set by hand.
async function blinksAgain(page, clip, what) {
  await page.evaluate(() => {
    globalThis.jambVisibility = "hidden";
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => globalThis.jambVisibility });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await page.waitForTimeout(16000);
  await page.evaluate(() => {
    globalThis.jambVisibility = "visible";
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await page.waitForTimeout(100);
  const shown = await page.screenshot({ clip });
  let again = false;
  for (let i = 0; i < 8 && !again; i++) {
    await page.waitForTimeout(150);
    again = !shown.equals(await page.screenshot({ clip }));
  }
  console.log(`caret blinks again when the page is shown again, in ${what}:`, again);
  if (!again) console.log(`FAIL: the caret of ${what} does not blink when the page is shown again`);
  return again;
}

async function main() {
  const server = await serve();
  const url = `http://127.0.0.1:${server.address().port}/`;
  // Without a GPU, Chromium draws WebGL with SwiftShader, on the CPU.
  const browser = await chromium.launch({ args: ["--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] });
  let failed = false;
  try {
    const gl = await load(browser, url, false, { permissions: ["clipboard-read", "clipboard-write"] });
    const context = await gl.evaluate(() => {
      const c = document.querySelector("canvas");
      return c.getContext("webgl2") ? "webgl2" : c.getContext("2d") ? "2d" : "none";
    });
    console.log("renderer:", context);
    if (context !== "webgl2") {
      console.log("FAIL: the page does not draw with WebGL 2");
      failed = true;
    }
    // The host script delivers the app's frames and input (see jamb.js);
    // without it the app pauses to collect memory as the pointer moves.
    if (!(await gl.evaluate(() => Boolean(globalThis.jambHost && globalThis.jambHost.ready)))) {
      console.log("FAIL: the page's host script, jamb.js, did not find the app's exports");
      failed = true;
    }
    const shotGL = await gl.screenshot();
    const cpu = await load(browser, url, true);
    const shotCPU = await cpu.screenshot();
    const { max, off } = await compare(cpu, shotGL, shotCPU);
    console.log(`WebGL 2 against the CPU: largest difference ${max}, ${(off * 100).toFixed(3)}% of pixels off by more than 2`);
    if (max > maxDelta || off > maxOff) {
      fs.writeFileSync("webgl.png", shotGL);
      fs.writeFileSync("cpu.png", shotCPU);
      console.log("FAIL: WebGL 2 draws different pixels from the CPU renderer (see webgl.png and cpu.png)");
      failed = true;
    }

    // typed clicks the text field of page, which moves the page's focus to
    // the element that takes text input, types "jamb" there, and reports
    // whether that is the element tag and the text reached the field, which
    // draws it.
    const typed = async (page, tag) => {
      const before = await page.screenshot({ clip: { x: fieldX - 100, y: fieldY - 16, width: 240, height: 32 } });
      await page.mouse.click(fieldX, fieldY);
      await page.waitForTimeout(300);
      const focused = await page.evaluate(() => document.activeElement.tagName);
      await page.keyboard.type("jamb");
      await page.waitForTimeout(300);
      const after = await page.screenshot({ clip: { x: fieldX - 100, y: fieldY - 16, width: 240, height: 32 } });
      console.log("focus after a click in the text field:", focused);
      if (focused !== tag) {
        console.log(`FAIL: a click in a text field does not give the ${tag} the focus`);
        return false;
      } else if (before.equals(after)) {
        console.log("FAIL: the text typed does not show in the field");
        return false;
      }
      return true;
    };
    // On a computer, the editable element lies over the field.
    if (!(await typed(gl, "DIV")) || !(await editable(gl, fieldX, fieldY))) failed = true;

    // The focused field's caret blinks, on and then off for 530 ms each: the
    // field draws differently within a blink. The page's focus moving to the
    // element that takes text input once made the app take its window as
    // inactive, which hides the caret.
    const clip = { x: fieldX - 100, y: fieldY - 16, width: 240, height: 32 };
    const first = await gl.screenshot({ clip });
    let blinks = false;
    for (let i = 0; i < 8 && !blinks; i++) {
      await gl.waitForTimeout(150);
      blinks = !first.equals(await gl.screenshot({ clip }));
    }
    console.log("caret blinks in the focused text field:", blinks);
    if (!blinks) {
      console.log("FAIL: the focused text field's caret does not blink");
      failed = true;
    }

    // The caret blinks again when the page is shown again (see blinksAgain).
    if (!(await blinksAgain(gl, clip, "the text field"))) failed = true;

    // On Android the textarea mirrors the field (see
    // internal/platform/web/mirror.go). Each step edits the textarea, or the
    // field through the app, and the textarea must then hold what the field
    // holds: the app writes its text to the textarea when they differ, which
    // is counted.
    const android = await load(browser, url, false, { hasTouch: true, userAgent: "Mozilla/5.0 (Linux; Android 15; Pixel 9) " +
      "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36" });
    if (!(await typed(android, "TEXTAREA")) || !(await mirrors(android, cdp(android)))) failed = true;
    await android.close();

    // On an iPhone the editable element lies over the field, laid out as the
    // field lays its text out (see overlay).
    const fieldsServer = await serve(fieldsDir);
    try {
      if (!(await overlay(browser, `http://127.0.0.1:${fieldsServer.address().port}/`))) failed = true;
      // Fields that a browser fills (see autofill).
      if (!(await autofill(browser, `http://127.0.0.1:${fieldsServer.address().port}/`))) failed = true;
      // The caret of an empty chat composer (see composerCaret).
      if (!(await composerCaret(browser, `http://127.0.0.1:${fieldsServer.address().port}/`))) failed = true;
    } finally {
      fieldsServer.close();
    }
  } finally {
    await browser.close();
    server.close();
  }
  process.exit(failed ? 1 : 0);
}

main().catch((e) => {
  console.error(e);
  process.exit(1);
});
