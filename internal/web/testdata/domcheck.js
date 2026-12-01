// Run terminal.js against a minimal fake DOM to surface runtime errors.
const fs = require('fs');
// fillStyles: every fill colour the page used for text (fillText), so a
// test can see which colour the screen was drawn in
const fillStyles = [];
// selRects: every rectangle filled in the copy-selection colour
const selRects = [];
// rects: every filled rectangle with its colour, for the colour checks
const rects = [];
const el = () => ({ value: '', options: [], style: {}, classList: { contains: () => false },
  // listeners are kept so a test can fire 'change' as a user would
  listeners: {}, addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); },
  fire(t) { (this.listeners[t] || []).forEach((f) => f({})); },
  appendChild() {}, insertBefore() {}, removeChild() {}, querySelectorAll: () => [], getBoundingClientRect: () => ({ left: 0, top: 0, width: 60, height: 30 }),
  getContext: () => ({ fillRect(x, y, w, h) {
    rects.push([this.fillStyle, x, y, w, h]);
    if (this.fillStyle === 'rgba(119,255,153,0.35)') selRects.push([x, y, w, h]);
  }, drawImage() {},
  fillText() { fillStyles.push(this.fillStyle); },
  createImageData: (w, h) => ({ data: new Uint8ClampedArray(w * h * 4) }), putImageData() {} }),
  set innerHTML(v) {}, focus() {}, clientWidth: 1000, clientHeight: 700, offsetHeight: 30, width: 300, height: 150 });
const els = {};
global.document = { getElementById: (id) => (els[id] = els[id] || el()), createElement: () => el(),
  addEventListener() {}, querySelector: () => null, querySelectorAll: () => [],
  body: { appendChild() {}, removeChild() {} }, activeElement: null, hasFocus: () => true };
// nativeApp: whether <html> has class native-app (the macOS and Linux
// apps add it); a test switches it to check both cases
let nativeApp = false;
global.document.documentElement = { classList: { contains: (c) => c === 'native-app' && nativeApp } };
global.window = { addEventListener() {}, innerHeight: 800, isSecureContext: true };
global.navigator = { platform: 'MacIntel', userAgent: 'test' };
// argv[3] (optional): JSON object preloaded into localStorage
const store = process.argv[3] ? JSON.parse(process.argv[3]) : {};
global.localStorage = { getItem: (k) => (k in store ? store[k] : null), setItem(k, v) { store[k] = v; } };
global.location = { protocol: 'http:', host: 'x' };
let lastWS = null;
global.WebSocket = function () { this.readyState = 0; lastWS = this; };
global.WebSocket.OPEN = 1;
// intervals: the page's timers (the blink phase); a test calls one to
// step the blink
const intervals = [];
global.setInterval = (f) => { intervals.push(f); return 0; };
try {
  new Function(fs.readFileSync(process.argv[2], 'utf8'))();
  console.log('ran OK');
  // the values the page restored, for the Go test
  const v = (id) => (els[id] ? els[id].value : undefined);
  console.log('VALUES ' + JSON.stringify({ host: v('host-input'), port: v('port-input'),
    model: v('model-select'), color: v('color-select'), codepage: v('codepage-select'),
    muteClick: els['mute-click'] ? els['mute-click'].checked : undefined,
    clickStyle: v('click-style') }));
  // tube (#crt) and picture (canvas) CSS sizes and the zoom label as
  // loaded, then after zoom in / out
  const zoomState = () => JSON.stringify({ crt: els.crt.style.width + 'x' + els.crt.style.height,
    w: els.screen.style.width, h: els.screen.style.height, label: els['btn-zoom-reset'].textContent });
  console.log('ZOOM load ' + zoomState());
  els['btn-zoom-in'].onclick(); console.log('ZOOM in ' + zoomState());
  for (let i = 0; i < 30; i++) els['btn-zoom-out'].onclick();
  console.log('ZOOM min ' + zoomState());
  els['btn-zoom-reset'].onclick(); console.log('ZOOM reset ' + zoomState());
  console.log('ZOOM saved ' + JSON.parse(store['webibm3477-settings']).zoom);
  // Settings take effect on 'change', with the dialog still open (Close
  // is never pressed here): colour redraws the screen, sound and mute
  // are saved and read live
  els['color-select'].value = 'amber'; els['color-select'].fire('change');
  els['sound-select'].value = 'off'; els['sound-select'].fire('change');
  els['mute-click'].checked = true; els['mute-click'].fire('change');
  const st = JSON.parse(store['webibm3477-settings']);
  console.log('LIVE ' + JSON.stringify({ fill: fillStyles[fillStyles.length - 1],
    color: st.color, sound: st.sound, muteClick: st.muteClick }));
  // Copy selection: a 6x3 screen (row 2 is the status row) with text,
  // blanks (0x40 and 0x00) and two blank non-display (password) cells.
  // Dragging over rows 0-1 must mark only the text and password cells.
  const ext = (r, c) => (r === 1 && (c === 1 || c === 2) ? 0x80 : 0);
  const codes = [0xC1, 0xC2, 0x40, 0x40, 0x40, 0xC3,
    0x40, 0x40, 0x40, 0x00, 0xC4, 0x40, 0x40, 0x40, 0x40, 0x40, 0x40, 0x40];
  const cells = [];
  codes.forEach((code, n) => cells.push(code, 0x20, ext(Math.floor(n / 6), n % 6)));
  const b64s = (a) => Buffer.from(a).toString('base64');
  const msg = (m) => lastWS.onmessage({ data: JSON.stringify(m) });
  msg({ type: 'font', font: b64s(new Uint8Array(0x8000)) });
  msg({ type: 'screen', rows: 3, cols: 6, cellw: 10, cellh: 10, cells: b64s(cells),
    currow: 0, curcol: 0, curon: false, led: 0, lines: [] });
  els.screen.listeners.mousedown[0]({ button: 0, clientX: 1, clientY: 1 });
  selRects.length = 0;
  els.screen.listeners.mousemove[0]({ clientX: 59, clientY: 19 });
  console.log('SEL ' + JSON.stringify(selRects));
  // Keys on the screen (navigator is a Mac here): key(o) presses a key
  // and reports whether the page cancelled it (preventDefault). In the
  // native app an unmapped Cmd key must not be cancelled, so the app's
  // menu gets Cmd+Q and Cmd+W; in a plain browser it is cancelled (Cmd+R
  // would reload the page). A plain letter is taken by the terminal.
  const key = (o) => {
    let cancelled = false;
    els.screen.listeners.keydown[0](Object.assign({ key: '', code: '', ctrlKey: false,
      shiftKey: false, altKey: false, metaKey: false, preventDefault() { cancelled = true; } }, o));
    return cancelled;
  };
  const keys = () => JSON.stringify({
    cmdQ: key({ key: 'q', code: 'KeyQ', metaKey: true }),
    cmdW: key({ key: 'w', code: 'KeyW', metaKey: true }),
    cmdR: key({ key: 'r', code: 'KeyR', metaKey: true }),
    letterA: key({ key: 'a', code: 'KeyA' }) });
  console.log('KEYS browser ' + keys());
  nativeApp = true;
  console.log('KEYS native ' + keys());
  nativeApp = false;
  // IBM 3486: picking it shows the Monitor select (3487 colour by
  // default, so the title says IBM 3487 and Text colour is locked to the
  // terminal's colours); the power request carries the monitor, and the
  // server's reply sets the select (here to the 3487 mono monitor).
  const sent = [];
  lastWS.readyState = 1;
  lastWS.send = (d) => sent.push(JSON.parse(d));
  const mon = () => JSON.stringify({ shown: els['monitor-item'].style.display,
    monitor: els['monitor-select'].value, title: document.title,
    colour: els['color-select'].value, locked: els['color-select'].disabled });
  els['model-select'].value = '3486'; els['model-select'].fire('change');
  console.log('MONITOR pick ' + mon());
  els['btn-power'].onclick();
  console.log('MONITOR sent ' + JSON.stringify({ model: sent[0].model, monitor: sent[0].monitor }));
  msg({ type: 'power', model: '3486', monitor: 'mono', on: true });
  console.log('MONITOR reply ' + mon());
  msg({ type: 'power', model: '3486', monitor: '3486', on: true }); // its own monitor
  console.log('MONITOR ba ' + mon());
  // The colour monitor: a 2x2 screen (row 1 is the status row) drawn from
  // the server's colors and palette: cell 0 reverse (attribute 01) in
  // yellow, cell 1 underlined (04) in white, with a steady block cursor.
  msg({ type: 'power', model: '3486', monitor: 'color', on: true });
  const pal = [[0, 192, 0], [255, 255, 255], [240, 112, 112], [0, 224, 224],
    [255, 255, 0], [255, 0, 255], [120, 144, 240]];
  rects.length = 0;
  msg({ type: 'screen', rows: 2, cols: 2, cellw: 10, cellh: 10, color: true, palette: pal,
    cells: b64s([0xC1, 0x01, 0, 0xC2, 0x04, 0, 0x40, 0x20, 0, 0x40, 0x20, 0]),
    colors: b64s([4, 1, 0, 0]), currow: 0, curcol: 1, curon: true,
    cursorBlock: true, cursorBlink: false, led: 0 });
  console.log('COLOUR ' + JSON.stringify(rects.filter((r) => r[0] !== '#000' &&
    r[0] !== 'rgba(119,255,153,0.35)'))); // not the selection left from above
  // Cursor blink: on a 2x2 blank screen an underline cursor at row 0,
  // column 1, drawn in both blink phases. phases() gives how many cursor
  // underlines each phase drew, sorted: a steady underline (cursorBlink:
  // false, a 3486/3487 Setup choice) is drawn in both, [1,1], also
  // during the blink-off phase; a blinking one in one only, [0,1].
  const underlines = () => rects.filter((r) => r[2] === 7 && r[4] === 2 && r[1] === 10).length;
  const blankCells = b64s([0x40, 0x20, 0, 0x40, 0x20, 0, 0x40, 0x20, 0, 0x40, 0x20, 0]);
  const phases = (blink) => {
    msg({ type: 'screen', rows: 2, cols: 2, cellw: 10, cellh: 10, cells: blankCells,
      currow: 0, curcol: 1, curon: true, cursorBlock: false, cursorBlink: blink, led: 0 });
    const n = [];
    for (let i = 0; i < 2; i++) {
      rects.length = 0;
      intervals[0](); // the next blink phase
      n.push(underlines());
    }
    return n.sort();
  };
  console.log('CURSOR ' + JSON.stringify({ steady: phases(false), blinking: phases(true) }));
  // CALC (status bar) is shown while a 3486/3487 is on, next to SETUP; a
  // click presses fn:Calc and releases it after a hold. It is hidden for
  // the 3477 and while off.
  const shown = (id) => els[id].style.display !== 'none';
  const links = () => JSON.stringify({ setup: shown('setup-link'), calc: shown('calc-link') });
  console.log('CALC 3486 ' + links());
  sent.length = 0;
  els['calc-link'].onclick({ preventDefault() {} });
  msg({ type: 'power', model: '3477', on: true });
  console.log('CALC 3477 ' + links());
  msg({ type: 'power', model: '3486', on: false });
  console.log('CALC off ' + links());
  // the release follows after the hold
  setTimeout(() => {
    console.log('CALC sent ' + JSON.stringify(sent.filter((m) => m.type === 'key')));
    // Key events out of order, as WKWebView (the macOS app) delivers them
    // at times: the second press of a key arrives before the release of
    // the first. Each press must still be a press of the terminal key
    // (released first), and a release without a press sends nothing.
    const kev = (type, o) => els.screen.listeners[type][0](Object.assign({ key: '', code: '',
      repeat: false, ctrlKey: false, shiftKey: false, altKey: false, metaKey: false,
      preventDefault() {} }, o));
    const keySeq = (k, code) => {
      kev('keyup', { key: k, code: code }); // a key an earlier check left held
      sent.length = 0;
      kev('keydown', { key: k, code: code });
      kev('keydown', { key: k, code: code });
      kev('keyup', { key: k, code: code });
      kev('keyup', { key: k, code: code });
      // an auto-repeat is passed on as a repeat, not released first
      kev('keydown', { key: k, code: code });
      kev('keydown', { key: k, code: code, repeat: true });
      kev('keyup', { key: k, code: code });
      return sent.filter((m) => m.type === 'key').map((m) => (m.down ? 'D ' : 'U ') + m.code).join(',');
    };
    console.log('ORDER enter ' + keySeq('Enter', 'Enter'));
    console.log('ORDER letter ' + keySeq('a', 'KeyA'));
  }, 300);
} catch (e) { console.log('RUNTIME ERROR:', e.message); process.exit(1); }
