// input: click-to-run previews, scaled to fit. Project text is never put in with innerHTML:
// the server renders it escaped, and this file only makes elements and sets attributes.
(() => {
  'use strict';
  const W = 800;
  const fit = (stage) => stage.style.setProperty('--s', String(stage.clientWidth / W));
  const ro = 'ResizeObserver' in window ? new ResizeObserver((es) => es.forEach((e) => fit(e.target))) : null;

  function run(stage) {
    const src = stage.dataset.src || '';
    if (!/^https:\/\/[^\s"'<>]+$/.test(src)) return; // only plain https links ever become a frame
    const f = document.createElement('iframe');
    f.setAttribute('sandbox', 'allow-scripts'); // no same-origin, no top navigation, no forms
    f.setAttribute('referrerpolicy', 'no-referrer');
    f.setAttribute('allow', '');
    f.setAttribute('title', 'preview: ' + (stage.dataset.title || 'project'));
    f.width = String(W);
    f.height = '400';
    f.src = src;
    const stop = document.createElement('button');
    stop.type = 'button';
    stop.className = 'k-btn stage-stop';
    stop.textContent = 'stop';
    stop.addEventListener('click', () => { f.remove(); stop.remove(); stage.classList.remove('is-running'); });
    stage.append(f, stop);
    stage.classList.add('is-running');
    fit(stage);
  }

  document.querySelectorAll('.stage').forEach((stage) => {
    fit(stage);
    if (ro) ro.observe(stage);
    const btn = stage.querySelector('.run');
    if (btn) btn.addEventListener('click', () => run(stage));
  });
})();
