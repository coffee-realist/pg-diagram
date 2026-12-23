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
  // fitRect shows the diagram rectangle in the canvas area below the
  // toolbar.
  function fitRect(x, y, w, h, maxScale) {
    var c = size(), pad = 24, top = bar.offsetHeight + 24;
    var aw = Math.max(1, c.w - 2 * pad), ah = Math.max(1, c.h - top - pad);
    s = clamp(Math.min(aw / w, ah / h, maxScale || MAX));
    // Centre of the free area, shifted down by the toolbar.
    cx = x + w / 2;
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
        if (y >= row.y && y < row.y + row.h) { return colTip(ri, row); }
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
    if (ev.target === q || ev.ctrlKey || ev.metaKey || ev.altKey) { return; }
    switch (ev.key) {
      case 'Escape': unpin(); hideTip(); break;
      case '/': ev.preventDefault(); q.focus(); q.select(); break;
      case '+': case '=': zoomCenter(1.25); break;
      case '-': zoomCenter(0.8); break;
      case '0': fit(); break;
      case '1': actual(); break;
      case 'f': if (canFull) { toggleFull(); } break;
      default: return;
    }
  });

  fit();
  apply();
})
