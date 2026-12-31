(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  // somebody spoke or voted: show the new state, but never while this person is writing
  const box = document.querySelector('[data-meeting]'); if (!box || !window.live) return;
  const id = +box.dataset.meeting, typed = () => [...box.querySelectorAll('textarea,input:not([type=hidden])')].some(e => /^(radio|checkbox)$/.test(e.type) ? e.checked !== e.defaultChecked : e.value !== e.defaultValue);
  const busy = () => box.dataset.keep !== undefined || box.querySelector('details[open]') || typed() || (box.contains(document.activeElement) && /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName));
  let wait = 0;
  window.live.addEventListener('meeting', e => {
    if (JSON.parse(e.data).id !== id) return;
    clearTimeout(wait);
    wait = setTimeout(async () => {
      if (!busy()) {
        try {
          const r = await fetch(location.pathname + location.search); if (!r.ok) throw 0;
          const d = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('[data-meeting]');
          if (d && !busy()) { box.innerHTML = d.innerHTML; return; }
        } catch {}
      }
      if (document.querySelector('.fresh')) return;
      const b = document.createElement('button'); b.className = 'btn fresh'; b.textContent = 'Something new was said. Show it'; b.onclick = () => location.reload(); document.body.append(b);
    }, 300);
  });
})();
(() => {
  // the form of a seat shows only what belongs to whoever speaks for it
  const f = document.getElementById('seat'); if (!f) return;
  const show = () => { const k = f.querySelector('[name=kind]:checked')?.value; f.querySelectorAll('[data-for]').forEach(e => e.hidden = !e.dataset.for.split(' ').includes(k)); };
  f.addEventListener('change', show); show();
})();
