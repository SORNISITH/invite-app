const $ = id => document.getElementById(id), all = [...document.querySelectorAll('.people li')], list = document.querySelector('.people'), box = $('send');
let now = null, changed = false, again = false; // again = a reminder
const left = () => all.filter(e => again ? 'remind' in e.dataset : !('sent' in e.dataset) && !e.classList.contains('off'));
const text = () => `${list.dataset.hello} ${now.dataset.name}\n${list.dataset.names}${again ? '\n' + list.dataset.askAgain : ''}`;
function open(guest) {
  now = guest;
  $('s_error').textContent = '';
  $('s_count').textContent = !left().length ? 'All links are sent' : again ? `${left().length} without an answer` : `${left().length} not sent yet`;
  $('s_sent').textContent = again ? 'Reminded, next guest' : 'Sent, next guest';
  $('s_name').textContent = guest.dataset.name; $('s_team').textContent = guest.dataset.team;
  $('s_qr').src = $('s_save').href = guest.dataset.do + '/qr.png'; $('s_save').download = guest.dataset.name + '.png';
  $('s_telegram').href = 'https://t.me/share/url?url=' + encodeURIComponent(guest.dataset.link) + '&text=' + encodeURIComponent(text());
  if (!box.open) box.showModal();
}
all.forEach(e => e.querySelector('.open').addEventListener('click', () => { again = false; open(e); }));
$('remind')?.addEventListener('click', () => { again = true; const guest = left()[0]; if (guest) open(guest); });
$('next')?.addEventListener('click', () => { again = false; const guest = left()[0]; if (guest) open(guest); else $('next').textContent = 'All links are sent'; });
$('find')?.addEventListener('input', event => { const q = event.target.value.trim().toLowerCase(); all.forEach(e => { e.hidden = !(e.dataset.name + ' ' + e.dataset.team).toLowerCase().includes(q); }); });
$('s_share').hidden = !navigator.share;
$('s_share').addEventListener('click', () => navigator.share({ text: text(), url: now.dataset.link }).catch(() => {}));
$('s_copy').addEventListener('click', async () => { try { await navigator.clipboard.writeText(now.dataset.link); $('s_copy').textContent = 'Copied'; } catch { prompt('Copy the link', now.dataset.link); } setTimeout(() => { $('s_copy').textContent = 'Copy the link'; }, 1500); });
$('s_sent').addEventListener('click', async () => {
  try {
    const answer = await fetch(now.dataset.do, { method: 'POST', body: new URLSearchParams({ do: again ? 'reminded' : 'sent' }) });
    if (!answer.ok) throw 0;
  } catch { $('s_error').textContent = 'Not saved, try again.'; return; }
  if (again) delete now.dataset.remind; else now.dataset.sent = '';
  changed = true;
  const guest = left()[0];
  if (guest) open(guest); else box.close();
});
$('s_close').addEventListener('click', () => box.close());
box.addEventListener('close', () => { if (changed) location.reload(); });

// The picture for chats: drawn here, because a browser can write Khmer correctly.
const data = $('preview') && JSON.parse($('preview').textContent);
if (data) {
  try {
    const load = src => new Promise((done, fail) => { const i = new Image(); i.onload = () => done(i); i.onerror = fail; i.src = src; });
    let back = '#' + data.ink, ink = '#ffe2b8', soft = '#ffffff', photo = data.cover;
    if (data.own) {
      const { card } = await (await fetch('/api/cards/' + data.id)).json(), titles = card.design.layers.filter(l => l.kind === 'text');
      back = card.design.color; photo = card.design.layers.find(l => l.fill && l.kind === 'picture' && l.url.startsWith('/api/files/'))?.url || photo;
      ink = (titles.find(l => l.text.includes('{names}')) || titles.sort((a, b) => b.size - a.size)[0])?.color || ink;
      soft = (titles.find(l => l.text.includes('{date}')) || {}).color || ink;
    }
    const canvas = Object.assign(document.createElement('canvas'), { width: 1200, height: 630 }), c = canvas.getContext('2d');
    c.fillStyle = back; c.fillRect(0, 0, 1200, 630);
    if (photo) {
      const image = await load(photo + (photo.includes('?') ? '' : '?w=1600')).catch(() => null);
      if (image) { const k = Math.max(1200 / image.naturalWidth, 630 / image.naturalHeight), w = image.naturalWidth * k, h = image.naturalHeight * k; c.drawImage(image, (1200 - w) / 2, (630 - h) / 3, w, h); const shade = c.createLinearGradient(0, 130, 0, 630); shade.addColorStop(0, back + '00'); shade.addColorStop(.75, back + 'e6'); shade.addColorStop(1, back); c.fillStyle = shade; c.fillRect(0, 0, 1200, 630); }
    }
    await Promise.allSettled(['60px Royal', '34px Text'].map(font => document.fonts.load(font, data.names + data.date + data.kind + 'a')));
    const write = (words, y, size, font, color) => { if (!words) return; c.font = `${size}px ${font}`; while (c.measureText(words).width > 1040 && size > 20) c.font = `${--size}px ${font}`; c.fillStyle = color; c.textAlign = 'center'; c.fillText(words, 600, y); };
    const low = photo ? 90 : 0;
    c.strokeStyle = ink; c.lineWidth = 4; c.strokeRect(28, 28, 1144, 574); c.lineWidth = 1.5; c.strokeRect(40, 40, 1120, 550);
    write(data.kind, 185 + low, 38, 'Royal,serif', soft); write(data.names, 325 + low, 104, 'Royal,serif', ink); write(data.date, 430 + low, 40, 'Text,system-ui,sans-serif', soft); write(data.place, 490 + low, 32, 'Text,system-ui,sans-serif', soft);
    const form = new FormData();
    form.append('file', new File([await new Promise(done => canvas.toBlob(done, 'image/jpeg', .88))], 'preview.jpg', { type: 'image/jpeg' }));
    const saved = await (await fetch('/api/files?public=1', { method: 'POST', body: form, headers: { Accept: 'application/json' } })).json();
    await fetch(`/events/${data.id}/preview`, { method: 'POST', body: new URLSearchParams({ link: saved.url }) });
  } catch (error) { console.warn('The picture for chats was not made, the simple one is used.', error); }
}
