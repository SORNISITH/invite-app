const state = document.getElementById('state');
const make = (tag, props = {}, ...children) => { const e = Object.assign(document.createElement(tag), props); e.append(...children); return e; };
// Each drop area keeps its links in a hidden field, one in each line.
for (const input of document.querySelectorAll('[type=file][data-to]')) {
  const area = input.closest('.drop'), grid = area.querySelector('.grid'), field = input.form.elements[input.dataset.to], song = input.dataset.to === 'music';
  let links = field.value.split(/\s+/).filter(Boolean), held = -1;
  const keep = () => {
    field.value = links.join('\n');
    grid.replaceChildren(...links.map((link, i) => {
      const look = song ? make('audio', { src: link, controls: true, preload: 'none' }) : make('img', { src: link + '?w=400', alt: 'Photo ' + (i + 1), draggable: false });
      const item = make('li', { draggable: !song && links.length > 1 }, look, make('button', { type: 'button', ariaLabel: 'Remove', title: 'Remove', textContent: '\u00d7', onclick: () => { links.splice(i, 1); keep(); state.textContent = 'Removed. Press Save to keep it.'; } }));
      if (i > 0) item.append(make('button', { type: 'button', className: 'before', ariaLabel: 'Move to the front', title: 'Move to the front', textContent: '\u2039', onclick: () => move(i, i - 1) }));
      item.ondragstart = event => { held = i; event.dataTransfer.setData('text/plain', ''); event.dataTransfer.effectAllowed = 'move'; };
      item.ondragend = () => { held = -1; for (const e of grid.children) e.classList.remove('to'); };
      item.ondragover = event => { if (held < 0) return; event.preventDefault(); for (const e of grid.children) e.classList.toggle('to', e === item); };
      item.ondrop = event => { if (held < 0) return; event.preventDefault(); event.stopPropagation(); move(held, i); held = -1; };
      return item;
    }));
  };
  const move = (from, to) => { links.splice(to, 0, ...links.splice(from, 1)); keep(); state.textContent = 'New order. Press Save to keep it.'; };
  const add = async files => {
    try {
      for (const [i, file] of (input.multiple ? files : files.slice(0, 1)).entries()) {
        state.textContent = `Uploading ${files.length > 1 ? `${i + 1} of ${files.length}, ` : ''}${file.name}…`;
        const body = new FormData();
        body.append('file', file);
        const answer = await fetch('/api/files?public=1', { method: 'POST', body, headers: { Accept: 'application/json' } }).catch(() => { throw new Error('No connection, try again.'); });
        const out = await answer.json().catch(() => ({}));
        if (!answer.ok) throw new Error(out.error || file.name + ' was not saved, try again.');
        if (out.type.startsWith('audio/') !== song) throw new Error(song ? 'Choose an MP3 file.' : 'Choose a picture.');
        links = input.multiple ? [...links, out.url] : [out.url];
        keep();
      }
      state.textContent = 'Added. Press Save to keep it.';
    } catch (error) { state.textContent = error.message; }
  };
  input.addEventListener('change', () => { const files = [...input.files]; input.value = ''; add(files); });
  area.addEventListener('dragover', event => { if (!event.dataTransfer.types.includes('Files')) return; event.preventDefault(); area.classList.add('over'); });
  area.addEventListener('dragleave', event => { if (!area.contains(event.relatedTarget)) area.classList.remove('over'); });
  area.addEventListener('drop', event => { if (!event.dataTransfer.files.length) return; event.preventDefault(); area.classList.remove('over'); add([...event.dataTransfer.files]); });
  keep();
}
// A file dropped beside an area must not replace the page.
for (const name of ['dragover', 'drop']) addEventListener(name, event => { if (event.dataTransfer.types.includes('Files')) event.preventDefault(); });
for (const button of document.querySelectorAll('[data-copy]')) button.addEventListener('click', async () => {
  const text = button.textContent;
  try { await navigator.clipboard.writeText(button.dataset.copy); button.textContent = 'Copied'; } catch { prompt('Copy the link', button.dataset.copy); }
  setTimeout(() => { button.textContent = text; }, 1500);
});
for (const form of document.querySelectorAll('[data-ask]')) form.addEventListener('submit', event => { if (!confirm(form.dataset.ask)) event.preventDefault(); });
document.getElementById('save')?.addEventListener('click', () => print());
document.querySelector('[name=color]')?.addEventListener('input', () => { document.querySelector('[name=own_color]').checked = true; });
