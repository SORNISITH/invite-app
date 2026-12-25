const state = document.getElementById('state');
for (const input of document.querySelectorAll('[type=file][data-to]')) input.addEventListener('change', async () => {
  const field = input.form.elements[input.dataset.to];
  try {
    for (const file of input.files) {
      state.textContent = 'Uploading ' + file.name + '…';
      const body = new FormData();
      body.append('file', file);
      const answer = await fetch('/api/files?public=1', { method: 'POST', body, headers: { Accept: 'application/json' } });
      const out = await answer.json().catch(() => ({}));
      if (!answer.ok) throw new Error(out.error || file.name + ' was not saved, try again.');
      field.value = input.multiple && field.value ? field.value + '\n' + out.url : out.url;
    }
    input.form.dispatchEvent(new Event('uploaded'));
    state.textContent = 'Added. Press Save to keep it.';
  } catch (error) { state.textContent = error.message; }
  input.value = '';
});
for (const field of document.querySelectorAll('#edit [readonly]')) {
  const button = Object.assign(document.createElement('button'), { type: 'button', className: 'link bad', textContent: 'Remove', hidden: !field.value });
  button.onclick = () => { field.value = ''; button.hidden = true; };
  field.closest('label').after(button);
  field.form.addEventListener('uploaded', () => { button.hidden = !field.value; });
}
for (const button of document.querySelectorAll('[data-copy]')) button.addEventListener('click', async () => {
  const text = button.textContent;
  try { await navigator.clipboard.writeText(button.dataset.copy); button.textContent = 'Copied'; } catch { prompt('Copy the link', button.dataset.copy); }
  setTimeout(() => { button.textContent = text; }, 1500);
});
for (const form of document.querySelectorAll('[data-ask]')) form.addEventListener('submit', event => { if (!confirm(form.dataset.ask)) event.preventDefault(); });
document.getElementById('save')?.addEventListener('click', () => print());
document.querySelector('[name=color]')?.addEventListener('input', () => { document.querySelector('[name=own_color]').checked = true; });
