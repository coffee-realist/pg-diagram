// pgdiagram script: pan, zoom, highlight, search and tooltips for one
// diagram. The page and the embeddable fragment share it; it is called with
// the id of its root element and touches nothing outside that element.
// All names come from untrusted SQL: text goes into the page only through
// textContent, never as markup.
(function (id) {
  'use strict';

  // The script sits inside its root. currentScript tells two copies of one
  // diagram on a wiki page apart; the id is for hosts that run scripts
  // elsewhere (jQuery-style insertion).
  var me = document.currentScript;
  var root = me && me.parentNode && me.parentNode.id === id ? me.parentNode : document.getElementById(id);
  if (!root || root.hasAttribute('data-pgd-ready')) { return; }
  root.setAttribute('data-pgd-ready', '');
  // From here on the script does what the CSS-only fallback did.
  root.classList.remove('pgd-nojs');
  function $(cls) { return root.querySelector('.' + cls); }

  var data = JSON.parse($('pgd-data').textContent);
  var wrap = $('pgd-canvas');
  var svg = wrap.querySelector('svg');
  var tip = $('pgd-tip');
  var q = $('pgd-q');
  var qn = $('pgd-count');
  var zlvl = $('pgd-lvl');
  var bar = $('pgd-bar');
  var toastEl = $('pgd-toast');
  var inline = root.classList.contains('pgd-inline');
  // Inside a wiki page (the fragment, or the page in an iframe) the wheel
  // scrolls the page, and zooming takes Ctrl, as in embedded maps.
  var framed = true;
  try { framed = window.self !== window.top; } catch (e) { /* cross-origin parent: framed */ }
  var embedded = inline || framed;
  if (embedded) { $('pgd-wheel').textContent = 'Ctrl + wheel'; }
  var rels = data.rels;
  var edges = data.edges;
  var W = data.w;
  var H = data.h;

  svg.removeAttribute('width');
  svg.removeAttribute('height');
  svg.setAttribute('preserveAspectRatio', 'xMidYMid meet');
  // Fading a thousand elements at once costs more than it pleases.
  if (data.rels.length + data.edges.length > 600) { svg.classList.add('big'); }

  // Elements by index.
  var relEl = [];
  svg.querySelectorAll('g.rel').forEach(function (g) { relEl[+g.getAttribute('data-i')] = g; });
  var edgeIdx = {};
  edges.forEach(function (e, j) { edgeIdx[e.id] = j; });
  var edgeEl = [];
  var lblEl = [];
  svg.querySelectorAll('g.fk, g.dep').forEach(function (g) { edgeEl[edgeIdx[g.id]] = g; });
  svg.querySelectorAll('g.lbl').forEach(function (g) { lblEl[edgeIdx[g.getAttribute('data-edge')]] = g; });
  var relEdges = rels.map(function () { return []; });
  edges.forEach(function (e, j) {
    relEdges[e.f].push(j);
    if (e.t !== e.f) { relEdges[e.t].push(j); }
  });
  // Collapsed references: foreign keys drawn as a note after the column
  // name instead of an edge. refsTo[t] lists the notes pointing at rel t as
  // {i: referring rel, k: row, el: note element}; noteEl finds a row's note.
  var relIdx = {};
  rels.forEach(function (r, i) { relIdx[r.id] = i; });
  var refsTo = rels.map(function () { return []; });
  var noteEl = {};
  svg.querySelectorAll('text.t-ref').forEach(function (el) {
    var g = el.closest('g.rel');
    var t = relIdx[el.getAttribute('data-ref')];
    if (!g || t === undefined) { return; }
    var n = { i: +g.getAttribute('data-i'), k: +el.getAttribute('data-row'), el: el };
    refsTo[t].push(n);
    noteEl[n.i + ':' + n.k] = el;
  });

  // View: scale s (screen px per diagram unit) and the diagram point at
  // the centre of the canvas.
  var MIN = 0.02, MAX = 8;
  // touched: the user moved the view, so resizes keep it instead of
  // fitting again (a fragment in a collapsed wiki section has no size yet).
  var s = 1, cx = W / 2, cy = H / 2, raf = 0, touched = false;

  function clamp(v) { return Math.min(MAX, Math.max(MIN, v)); }
  function size() { return { w: wrap.clientWidth || 1, h: wrap.clientHeight || 1 }; }
  function apply() {
    raf = 0;
    var c = size();
    var vw = c.w / s, vh = c.h / s;
    svg.setAttribute('viewBox', (cx - vw / 2) + ' ' + (cy - vh / 2) + ' ' + vw + ' ' + vh);
    zlvl.textContent = Math.round(s * 100) + '%';
  }
  function schedule() { if (!raf) { raf = requestAnimationFrame(apply); } }
  // side returns the width the open history panel takes at the right
  // edge, or 0 when it is closed or sits at the bottom of a narrow canvas.
  function side() {
    var p = root.querySelector('.pgd-hist');
    return p && p.open && p.offsetTop < bar.offsetTop + bar.offsetHeight ? p.offsetWidth + 12 : 0;
  }
  // fitRect shows the diagram rectangle in the canvas area below the
  // toolbar and left of the history panel.
  function fitRect(x, y, w, h, maxScale) {
    var c = size(), pad = 24, top = bar.offsetHeight + 24, right = side();
    var aw = Math.max(1, c.w - 2 * pad - right), ah = Math.max(1, c.h - top - pad);
    s = clamp(Math.min(aw / w, ah / h, maxScale || MAX));
    // Centre of the free area, shifted down by the toolbar and left by
    // the panel.
    cx = x + w / 2 + right / 2 / s;
    cy = y + h / 2 - (top - pad) / 2 / s;
    schedule();
  }
  function fit() { fitRect(0, 0, W, H, 1); touched = false; }
  function actual() { s = 1; touched = true; schedule(); }
  function resized() { if (touched) { schedule(); } else { fit(); } }
  function zoomAt(f, px, py) {
    var c = size();
    var wx = cx + (px - c.w / 2) / s, wy = cy + (py - c.h / 2) / s;
    s = clamp(s * f);
    touched = true;
    cx = wx - (px - c.w / 2) / s;
    cy = wy - (py - c.h / 2) / s;
    schedule();
  }
  function zoomCenter(f) { var c = size(); zoomAt(f, c.w / 2, c.h / 2); }
  function toDiagram(ev) {
    var r = wrap.getBoundingClientRect(), c = size();
    return { x: cx + (ev.clientX - r.left - c.w / 2) / s, y: cy + (ev.clientY - r.top - c.h / 2) / s };
  }

  function full() { return (document.fullscreenElement || document.webkitFullscreenElement) === root; }
  var toastTimer = 0;
  function toast() {
    toastEl.classList.add('on');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { toastEl.classList.remove('on'); }, 1200);
  }
  wrap.addEventListener('wheel', function (ev) {
    if (embedded && !ev.ctrlKey && !ev.metaKey && !full()) { toast(); return; }
    ev.preventDefault();
    var r = wrap.getBoundingClientRect();
    var d = ev.deltaMode === 1 ? ev.deltaY * 16 : ev.deltaY;
    zoomAt(Math.exp(-d * 0.0015), ev.clientX - r.left, ev.clientY - r.top);
  }, { passive: false });
  if (window.ResizeObserver) { new ResizeObserver(resized).observe(wrap); } else { window.addEventListener('resize', resized); }
  $('pgd-zin').addEventListener('click', function () { zoomCenter(1.25); });
  $('pgd-zout').addEventListener('click', function () { zoomCenter(0.8); });
  $('pgd-zfit').addEventListener('click', fit);
  $('pgd-z1').addEventListener('click', actual);

  // Full screen, for a diagram squeezed into a wiki page.
  var canFull = embedded && !!(document.fullscreenEnabled || document.webkitFullscreenEnabled);
  function toggleFull() {
    var p = full() ? (document.exitFullscreen || document.webkitExitFullscreen).call(document)
      : (root.requestFullscreen || root.webkitRequestFullscreen).call(root);
    // Refused (no user gesture, or a host that forbids it): nothing to do.
    if (p && p.catch) { p.catch(function () {}); }
  }
  if (canFull) {
    $('pgd-fs').hidden = false;
    $('pgd-fs').addEventListener('click', toggleFull);
  }

  // Highlighting.
  var lit = [], pinned = null;

  function clearHL() {
    lit.forEach(function (el) { el.classList.remove('hl', 'on'); });
    lit = [];
    svg.classList.remove('focus');
  }
  function light(el) { if (el) { el.classList.add('hl'); lit.push(el); } }
  function lightEdge(j) {
    var e = edges[j];
    light(edgeEl[j]);
    light(lblEl[j]);
    light(relEl[e.f]);
    light(relEl[e.t]);
  }
  function focus(t) {
    clearHL();
    svg.classList.add('focus');
    if (t.kind === 'rel') {
      relEdges[t.i].forEach(lightEdge);
      refsTo[t.i].forEach(function (n) { light(relEl[n.i]); light(n.el); });
      light(relEl[t.i]);
      relEl[t.i].classList.add('on');
    } else if (t.kind === 'ref') {
      // A row with a collapsed reference: its table, its note and the
      // table it refers to.
      light(relEl[t.i]);
      light(noteEl[t.i + ':' + t.k]);
      light(relEl[t.t]);
      relEl[t.t].classList.add('on');
    } else {
      lightEdge(t.i);
    }
  }
  function same(a, b) { return a && b && a.kind === b.kind && a.i === b.i && a.k === b.k; }
  // refRow returns the row of rel i under diagram point p when that row has
  // a collapsed reference, or -1.
  function refRow(i, p) {
    var rows = rels[i].rows || [];
    for (var k = 0; k < rows.length; k++) {
      var row = rows[k];
      if (p.y >= row.y && p.y < row.y + row.h) { return row.rf && row.rf in relIdx ? k : -1; }
    }
    return -1;
  }
  function target(el, ev) {
    if (!el || !el.closest) { return null; }
    var g = el.closest('g.rel');
    if (g) {
      var i = +g.getAttribute('data-i');
      var k = refRow(i, toDiagram(ev));
      if (k >= 0) { return { kind: 'ref', i: i, k: k, t: relIdx[rels[i].rows[k].rf] }; }
      return { kind: 'rel', i: i };
    }
    g = el.closest('g.fk, g.dep');
    if (g && g.id in edgeIdx) { return { kind: 'edge', i: edgeIdx[g.id] }; }
    g = el.closest('g.lbl');
    if (g && g.getAttribute('data-edge') in edgeIdx) { return { kind: 'edge', i: edgeIdx[g.getAttribute('data-edge')] }; }
    return null;
  }
  function unpin() { pinned = null; clearHL(); }

  // Set by the history below when the diagram has one.
  var histRelTip = function () {}, histColTip = function () {};

  // Tooltips: built with textContent only.
  function line(cls, text) {
    var d = document.createElement('div');
    if (cls) { d.className = cls; }
    d.textContent = text;
    tip.appendChild(d);
    return d;
  }
  function span(parent, cls, text) {
    var e = document.createElement('span');
    if (cls) { e.className = cls; }
    e.textContent = text;
    parent.appendChild(e);
  }
  function fkTargets(ri, col) {
    var out = [];
    edges.forEach(function (e) {
      if (e.k !== 'fk' || e.f !== ri) { return; }
      var k = e.c.indexOf(col);
      if (k >= 0) { out.push(rels[e.t].id + '.' + (e.r[k] || '?')); }
    });
    return out;
  }
  function relTip(ri, p) {
    var r = rels[ri];
    var y = p.y;
    if (y > r.y + r.hh) {
      var rows = r.rows || [];
      for (var k = 0; k < rows.length; k++) {
        var row = rows[k];
        if (y >= row.y && y < row.y + row.h) { colTip(ri, row); histColTip(ri, k); return true; }
      }
      var ixs = r.ix || [];
      for (k = 0; k < ixs.length; k++) {
        if (y >= ixs[k].y && y < ixs[k].y + ixs[k].h) {
          line('h', ixs[k].n);
          line('m', ixs[k].d);
          return true;
        }
      }
    }
    line('h', r.id);
    var sub = r.kind;
    if (r.partOf) { sub += ', partition of ' + r.partOf; }
    var n = (r.rows || []).length + (r.hidden || 0);
    sub += ' · ' + n + (n === 1 ? ' column' : ' columns');
    line('s', sub);
    if (r.refs) { line('s', 'referenced by ' + r.refs + (r.refs === 1 ? ' foreign key' : ' foreign keys') + ' shown as column notes'); }
    if (r.comment) { line('c', r.comment); }
    histRelTip(ri);
    return true;
  }
  function colTip(ri, row) {
    var h = line('h', row.n + '  ');
    span(h, 'm', row.t);
    var facts = [];
    facts.push(row.nn ? 'not null' : 'nullable');
    if (row.k) { facts.push(row.k.replace('PK', 'primary key').replace('FK', 'foreign key').replace('UQ', 'unique').replace('IX', 'indexed')); }
    line('s', facts.join(' · '));
    fkTargets(ri, row.n).forEach(function (t) { line('s', '→ ' + t); });
    if (row.rf) { line('s', '→ ' + row.rf + ' (not drawn as an edge)'); }
    if (row.d) { line('m', 'default ' + row.d); }
    if (row.g) { line('m', 'generated ' + row.g); }
    if (row.e) { line('m', row.e.join(' | ')); }
    if (row.c) { line('c', row.c); }
    return true;
  }
  function edgeTip(j) {
    var e = edges[j], from = rels[e.f].id, to = rels[e.t].id;
    if (e.k === 'dep') {
      line('h', from);
      line('s', 'view depends on ' + to);
      return true;
    }
    line('h', e.n || 'foreign key');
    line('m', from + ' (' + e.c.join(', ') + ')');
    line('m', '→ ' + to + ' (' + e.r.join(', ') + ')');
    var facts = [e.nl ? 'optional (nullable)' : 'required'];
    if (e.od) { facts.push('on delete ' + e.od.toLowerCase()); }
    if (e.ou) { facts.push('on update ' + e.ou.toLowerCase()); }
    line('s', facts.join(' · '));
    return true;
  }
  function showTip(t, ev) {
    tip.textContent = '';
    if (t.kind === 'edge') { edgeTip(t.i); } else { relTip(t.i, toDiagram(ev)); }
    tip.hidden = false;
    // The tip is positioned inside the root, which is the window for the
    // page and a box for the fragment.
    var r = root.getBoundingClientRect();
    var pad = 14, tw = tip.offsetWidth, th = tip.offsetHeight;
    var px = ev.clientX - r.left, py = ev.clientY - r.top;
    var x = px + pad, y = py + pad;
    if (x + tw > r.width - 4) { x = px - pad - tw; }
    if (y + th > r.height - 4) { y = py - pad - th; }
    tip.style.left = Math.max(4, x) + 'px';
    tip.style.top = Math.max(4, y) + 'px';
  }
  function hideTip() { tip.hidden = true; }

  // Pointer: drag pans, a click without movement pins or clears.
  var drag = null, hover = null;

  wrap.addEventListener('pointerdown', function (ev) {
    if (ev.button !== 0) { return; }
    if (inline) { root.focus({ preventScroll: true }); }
    drag = { x: ev.clientX, y: ev.clientY, cx: cx, cy: cy, moved: false, t: target(ev.target, ev) };
    wrap.setPointerCapture(ev.pointerId);
  });
  wrap.addEventListener('pointermove', function (ev) {
    if (drag) {
      var dx = ev.clientX - drag.x, dy = ev.clientY - drag.y;
      if (!drag.moved && Math.abs(dx) + Math.abs(dy) > 3) {
        drag.moved = true;
        wrap.classList.add('panning');
        hideTip();
      }
      if (drag.moved) {
        touched = true;
        cx = drag.cx - dx / s;
        cy = drag.cy - dy / s;
        schedule();
      }
      return;
    }
    var t = target(ev.target, ev);
    if (!same(t, hover)) {
      hover = t;
      if (!pinned) { if (t) { focus(t); } else { clearHL(); } }
    }
    if (t) { showTip(t, ev); } else { hideTip(); }
  });
  wrap.addEventListener('pointerup', function (ev) {
    if (!drag) { return; }
    var d = drag;
    drag = null;
    wrap.classList.remove('panning');
    if (wrap.hasPointerCapture(ev.pointerId)) { wrap.releasePointerCapture(ev.pointerId); }
    if (d.moved) { return; }
    if (!d.t) { unpin(); return; }
    if (same(d.t, pinned)) { unpin(); hover = null; return; }
    pinned = d.t;
    focus(d.t);
  });
  wrap.addEventListener('pointerleave', function () {
    hideTip();
    hover = null;
    if (!pinned && !drag) { clearHL(); }
  });

  // Search.
  var matches = [], mi = -1;

  function search() {
    matches.forEach(function (i) { relEl[i].classList.remove('match'); });
    matches = [];
    mi = -1;
    var text = q.value.trim().toLowerCase();
    if (!text) {
      svg.classList.remove('searching');
      qn.textContent = '';
      return;
    }
    rels.forEach(function (r, i) { if (r.id.toLowerCase().indexOf(text) >= 0) { matches.push(i); } });
    matches.forEach(function (i) { relEl[i].classList.add('match'); });
    svg.classList.add('searching');
    qn.textContent = matches.length ? matches.length + ' found' : 'none';
  }
  function next() {
    if (!matches.length) { return; }
    mi = (mi + 1) % matches.length;
    var r = rels[matches[mi]];
    fitRect(r.x, r.y, r.w, r.h, Math.max(s, 1));
    touched = true;
    pinned = { kind: 'rel', i: matches[mi] };
    focus(pinned);
    qn.textContent = (mi + 1) + ' / ' + matches.length;
  }
  q.addEventListener('input', search);
  q.addEventListener('keydown', function (ev) {
    if (ev.key === 'Enter') { ev.preventDefault(); next(); }
    if (ev.key === 'Escape') { q.value = ''; search(); q.blur(); unpin(); }
  });

  // The page takes keys from the whole document, the fragment only while
  // it has focus, so typing elsewhere on a wiki page is left alone.
  (inline ? root : document).addEventListener('keydown', function (ev) {
    if (ev.target.tagName === 'INPUT' || ev.ctrlKey || ev.metaKey || ev.altKey) { return; }
    switch (ev.key) {
      case 'Escape': unpin(); hideTip(); break;
      case '/': ev.preventDefault(); q.focus(); q.select(); break;
      case '+': case '=': zoomCenter(1.25); break;
      case '-': zoomCenter(0.8); break;
      case '0': fit(); break;
      case '1': actual(); break;
      case 'f': if (canFull) { toggleFull(); } break;
      case '[': if (migs.length) { setN(hN - 1); } break;
      case ']': if (migs.length) { setN(hN + 1); } break;
      default: return;
    }
  });


  // Migration history: highlight what the latest migrations changed.
  // migs lists the migrations oldest first; each change carries the box,
  // row, edge or index row it is about today (b, row, e, ix, cells), or
  // none when that object is gone or not drawn.
  var migs = data.migs || [];
  var hist = $('pgd-hist');
  var NS = 'http://www.w3.org/2000/svg';
  // Rank of the marks: a table created in the range is "new" whatever
  // else happened to it, and a rename tells more than a change.
  var RANK = { add: 3, ren: 2, chg: 1 };
  var OPMARK = { add: 'add', rename: 'ren', alter: 'chg', drop: 'chg' };
  var GLYPH = { add: '+', drop: '−', alter: '~', rename: '↦' };
  var hN = 0, preview = -1, fade = true, marked = [], drawn = [];
  // Per element, the migrations that touched it, oldest first: for the
  // tooltips' "added in ..." lines.
  var relHist = {}, rowHist = {};
  migs.forEach(function (m, k) {
    (m.c || []).forEach(function (c) {
      if (c.b === undefined) { return; }
      (relHist[c.b] = relHist[c.b] || []).push({ k: k, c: c });
      if (c.row !== undefined) { (rowHist[c.b + ':' + c.row] = rowHist[c.b + ':' + c.row] || []).push({ k: k, c: c }); }
    });
  });
  function migLabel(k) { var m = migs[k]; return m.v ? m.v + ' ' + m.n : m.n; }
  function stronger(a, b) { return !a || RANK[b] > RANK[a] ? b : a; }

  // marks returns what migrations lo..hi changed, per scene element.
  function marks(lo, hi) {
    var r = { rel: {}, row: {}, ix: {}, edge: {}, count: {}, list: {} };
    for (var k = lo; k <= hi; k++) {
      (migs[k].c || []).forEach(function (c) {
        var m = OPMARK[c.o];
        if (c.cells) {
          c.cells.forEach(function (cell) {
            r.rel[cell[0]] = stronger(r.rel[cell[0]], 'chg');
            r.row[cell[0] + ':' + cell[1]] = stronger(r.row[cell[0] + ':' + cell[1]], 'chg');
          });
        }
        if (c.b === undefined) { return; }
        var b = c.b;
        (r.list[b] = r.list[b] || []).push({ k: k, c: c });
        var n = r.count[b] = r.count[b] || { add: 0, drop: 0, chg: 0, ren: false, isNew: false };
        if (c.k === 'rel') {
          if (c.o === 'add') { n.isNew = true; } else if (c.o === 'rename') { n.ren = true; } else { n.chg++; }
          r.rel[b] = stronger(r.rel[b], m === 'chg' ? 'chg' : m);
          return;
        }
        if (c.o === 'add') { n.add++; } else if (c.o === 'drop') { n.drop++; } else { n.chg++; }
        r.rel[b] = stronger(r.rel[b], 'chg');
        if (c.o === 'drop') { return; }
        if (c.row !== undefined) { r.row[b + ':' + c.row] = stronger(r.row[b + ':' + c.row], m); }
        if (c.ix !== undefined) { r.ix[b + ':' + c.ix] = stronger(r.ix[b + ':' + c.ix], m); }
        if (c.e !== undefined) { r.edge[c.e] = stronger(r.edge[c.e], m); }
      });
    }
    return r;
  }

  function el(name, attrs) {
    var e = document.createElementNS(NS, name);
    for (var a in attrs) { e.setAttribute(a, attrs[a]); }
    return e;
  }
  function clearMarks() {
    marked.forEach(function (e) { e.classList.remove('ch', 'ch-add', 'ch-chg', 'ch-ren'); });
    drawn.forEach(function (e) { e.parentNode.removeChild(e); });
    marked = [];
    drawn = [];
    svg.classList.remove('chfade');
  }
  function mark(e, m) { if (e) { e.classList.add('ch', 'ch-' + m); marked.push(e); } }
  // band tints a row of a box and puts a bar at its left edge.
  function band(i, y, h, m) {
    var r = rels[i], g = relEl[i];
    if (!g) { return; }
    var before = g.querySelector('text');
    [el('rect', { 'class': 'chrow tint ' + m, x: r.x + 1, y: y, width: r.w - 2, height: h }),
      el('rect', { 'class': 'chrow ' + m, x: r.x + 1, y: y, width: 3, height: h })].forEach(function (e) {
      g.insertBefore(e, before);
      drawn.push(e);
    });
  }
  // badge puts a pill with a short summary on the top edge of a box. Its
  // width waits for placeBadges, which measures all of them at once: one
  // layout instead of one per badge.
  var pending = [];
  function badge(i, text, m) {
    var r = rels[i], g = relEl[i];
    if (!g) { return; }
    var b = el('g', { 'class': 'chbadge ' + m });
    var t = el('text', { y: r.y + 3.5, 'text-anchor': 'end' });
    t.textContent = text;
    var rect = el('rect', { y: r.y - 7, height: 14, rx: 7 });
    b.appendChild(rect);
    b.appendChild(t);
    g.appendChild(b);
    drawn.push(b);
    pending.push({ t: t, rect: rect, right: r.x + r.w - 8, text: text });
  }
  function placeBadges() {
    pending.forEach(function (p) { p.w = (p.t.getComputedTextLength ? p.t.getComputedTextLength() : p.text.length * 6) + 12; });
    pending.forEach(function (p) {
      p.t.setAttribute('x', p.right - 6);
      p.rect.setAttribute('x', p.right - p.w);
      p.rect.setAttribute('width', p.w);
    });
    pending = [];
  }
  function badgeText(n) {
    if (n.isNew) { return 'new'; }
    var parts = [];
    if (n.ren) { parts.push('renamed'); }
    if (n.add) { parts.push('+' + n.add); }
    if (n.drop) { parts.push('−' + n.drop); }
    if (n.chg) { parts.push('~' + n.chg); }
    return parts.join(' ');
  }

  var shown = null; // the marks on screen, for tooltips and "Show"
  function paint(lo, hi) {
    clearMarks();
    shown = null;
    if (lo > hi) { return; }
    var r = shown = marks(lo, hi);
    r.lo = lo;
    r.hi = hi;
    Object.keys(r.rel).forEach(function (i) {
      mark(relEl[i], r.rel[i]);
      if (r.count[i]) { badge(+i, badgeText(r.count[i]), r.rel[i]); }
    });
    placeBadges();
    Object.keys(r.row).forEach(function (key) {
      var p = key.split(':'), i = +p[0], row = (rels[i].rows || [])[+p[1]];
      if (row && !(r.count[i] && r.count[i].isNew)) { band(i, row.y, row.h, r.row[key]); }
    });
    Object.keys(r.ix).forEach(function (key) {
      var p = key.split(':'), i = +p[0], ix = (rels[i].ix || [])[+p[1]];
      if (ix && !(r.count[i] && r.count[i].isNew)) { band(i, ix.y, ix.h, r.ix[key]); }
    });
    Object.keys(r.edge).forEach(function (j) {
      mark(edgeEl[j], r.edge[j]);
      mark(lblEl[j], r.edge[j]);
    });
    // An edge between two changed tables stays clear of the fading too.
    edges.forEach(function (e, j) {
      if (!r.edge[j] && r.rel[e.f] && r.rel[e.t] && edgeEl[j]) { edgeEl[j].classList.add('ch'); marked.push(edgeEl[j]); }
    });
    if (fade) { svg.classList.add('chfade'); }
  }

  var list, items = [], hn, hr, hsum;
  function refresh() {
    var total = migs.length;
    if (preview >= 0) { paint(preview, preview); } else { paint(total - hN, total - 1); }
    items.forEach(function (li, k) { li.classList.toggle('in', k >= total - hN); });
    hn.value = hN;
    hr.value = hN;
    hsum.textContent = hN ? (hN === 1 ? 'latest of ' + total : 'last ' + hN + ' of ' + total) : 'off';
  }
  function setN(n) {
    hN = Math.max(0, Math.min(migs.length, n | 0));
    preview = -1;
    refresh();
  }
  function zoomTo(boxes) {
    var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    boxes.forEach(function (i) {
      var r = rels[i];
      x0 = Math.min(x0, r.x); y0 = Math.min(y0, r.y);
      x1 = Math.max(x1, r.x + r.w); y1 = Math.max(y1, r.y + r.h);
    });
    if (x0 < x1) { fitRect(x0 - 20, y0 - 20, x1 - x0 + 40, y1 - y0 + 40, Math.max(s, 1)); touched = true; }
  }

  // changeLine describes a change in the list: the target in bold, the
  // detail after it.
  function changeLine(c) {
    var li = document.createElement('li');
    li.className = 'op-' + c.o;
    var mk = c.o === 'drop' ? 'del' : OPMARK[c.o];
    span(li, 'g ' + mk + '-t', GLYPH[c.o] || '?');
    var what, target, detail = c.d || '';
    switch (c.k) {
      case 'rel':
        what = c.o === 'alter' ? 'table' : (c.d || 'table');
        detail = c.o === 'alter' ? c.d : '';
        target = c.o === 'rename' ? c.w + ' → ' + c.r : c.r;
        break;
      case 'col':
        what = 'column';
        target = c.o === 'rename' ? c.r + '.' + c.w + ' → ' + c.n : c.r + '.' + c.n;
        break;
      case 'type':
        what = 'type';
        target = c.n;
        break;
      default:
        what = { pk: 'primary key', fk: 'foreign key', uq: 'unique', ix: 'index' }[c.k] || c.k;
        target = c.r + (c.n ? ' ' + (c.o === 'rename' ? c.w + ' → ' + c.n : c.n) : '');
    }
    li.appendChild(document.createTextNode(what + ' '));
    var b = document.createElement('b');
    b.textContent = target;
    li.appendChild(b);
    if (detail) { li.appendChild(document.createTextNode(' ')); span(li, 'd', detail); }
    if (c.b !== undefined) {
      li.classList.add('go');
      li.title = 'Show ' + rels[c.b].id;
      li.addEventListener('click', function () {
        zoomTo([c.b]);
        pinned = { kind: 'rel', i: c.b };
        focus(pinned);
      });
    }
    return li;
  }
  function counts(m) {
    var a = 0, d = 0, x = 0;
    (m.c || []).forEach(function (c) { if (c.o === 'add') { a++; } else if (c.o === 'drop') { d++; } else { x++; } });
    var out = [];
    if (a) { out.push(['add-t', '+' + a]); }
    if (d) { out.push(['del-t', '−' + d]); }
    if (x) { out.push(['chg-t', '~' + x]); }
    return out;
  }
  function buildList() {
    list = $('pgd-hlist');
    for (var k = migs.length - 1; k >= 0; k--) {
      (function (k) {
        var m = migs[k];
        var li = document.createElement('li');
        li.className = 'pgd-m';
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'pgd-mh';
        btn.title = m.f;
        span(btn, 'v', m.v || '');
        span(btn, 'n', m.n || m.f);
        var c = document.createElement('span');
        c.className = 'c';
        var cs = counts(m);
        if (!cs.length) { c.textContent = '–'; c.title = 'no change to the diagram'; }
        cs.forEach(function (p, i) { if (i) { c.appendChild(document.createTextNode(' ')); } span(c, p[0], p[1]); });
        btn.appendChild(c);
        li.appendChild(btn);
        var ul = document.createElement('ul');
        ul.className = 'pgd-mc';
        (m.c || []).forEach(function (ch) { ul.appendChild(changeLine(ch)); });
        li.appendChild(ul);
        btn.addEventListener('click', function () {
          var n = migs.length - k;
          if (hN === n && li.classList.contains('open')) { li.classList.remove('open'); return; }
          li.classList.add('open');
          setN(n);
        });
        btn.addEventListener('mouseenter', function () { preview = k; refresh(); });
        btn.addEventListener('mouseleave', function () { if (preview === k) { preview = -1; refresh(); } });
        btn.addEventListener('focus', function () { preview = k; refresh(); });
        btn.addEventListener('blur', function () { if (preview === k) { preview = -1; refresh(); } });
        items[k] = li;
        list.appendChild(li);
      })(k);
    }
  }

  // Lines for the tooltips: when a table or a column came and last changed,
  // and what the highlighted migrations did to a table.
  // born is the entry that created the object, when the history has it.
  function provenance(h, born) {
    if (born) { line('s ch', 'added in ' + migLabel(born.k)); }
    var last = h && h.length ? h[h.length - 1] : null;
    if (last && last !== born) { line('s', (last.c.o === 'rename' ? 'renamed' : 'changed') + ' in ' + migLabel(last.k)); }
  }
  function created(h) { return h && h[0].c.k === 'rel' && h[0].c.o === 'add' ? h[0] : null; }
  histRelTip = function (ri) {
    provenance(relHist[ri], created(relHist[ri]));
    var l = shown && shown.list[ri];
    if (!l) { return; }
    var head = shown.lo === shown.hi ? migLabel(shown.lo) : 'the last ' + (shown.hi - shown.lo + 1) + ' migrations';
    line('s ch', 'In ' + head + ':');
    l.slice(0, 10).forEach(function (x) {
      var d = line('m', '');
      span(d, x.c.o === 'drop' ? 'del-t' : OPMARK[x.c.o] + '-t', (GLYPH[x.c.o] || '') + ' ');
      d.appendChild(document.createTextNode((x.c.k === 'rel' ? (x.c.o === 'rename' ? 'was ' + x.c.w : x.c.d || 'table') :
        (x.c.n || x.c.k) + (x.c.o === 'rename' ? ' (was ' + x.c.w + ')' : '') + (x.c.d ? ': ' + x.c.d : ''))));
    });
    if (l.length > 10) { line('s', '… ' + (l.length - 10) + ' more'); }
  };
  histColTip = function (ri, k) {
    var h = rowHist[ri + ':' + k];
    // A column the table was created with has no entry of its own.
    provenance(h, h && h[0].c.o === 'add' ? h[0] : created(relHist[ri]));
  };

  if (hist && migs.length) {
    hn = $('pgd-hn');
    hr = $('pgd-hr');
    hsum = $('pgd-hsum');
    hN = Math.max(0, Math.min(migs.length, +hn.value || 0));
    buildList();
    // On a narrow canvas the open panel would cover half the diagram.
    if (wrap.clientWidth && wrap.clientWidth <= 760) { hist.open = false; }
    if (hN && items[migs.length - 1]) { items[migs.length - 1].classList.add('open'); }
    hn.addEventListener('input', function () { setN(+hn.value); });
    hr.addEventListener('input', function () { setN(+hr.value); });
    hist.addEventListener('toggle', resized);
    $('pgd-hf').addEventListener('change', function (ev) { fade = ev.target.checked; refresh(); });
    $('pgd-hfit').addEventListener('click', function () { if (shown) { zoomTo(Object.keys(shown.rel).map(Number)); } });
    refresh();
  }

  fit();
  apply();
})
