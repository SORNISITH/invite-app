const letter = document.getElementById('letter'), card = document.querySelector('nz-card');
const begin = () => {
  document.querySelectorAll('[data-art]').forEach(e => { e.src = e.dataset.art; });
  card?.play?.();
  document.querySelector('.nz-code')?.contentWindow.postMessage('open', '*'); // own code can wait for it
};
if (letter.hidden) begin();
else {
  card?.setAttribute('wait', '');
  letter.querySelector('button').addEventListener('click', () => {
    try { sessionStorage.setItem('open ' + location.pathname, '1'); } catch {}
    if (location.pathname.startsWith('/i/')) fetch(location.pathname + '/seen', { method: 'POST', keepalive: true }).catch(() => {}); // the tap and not the page: chats open links too
    letter.classList.add('open');
    if (card?.song && music) music.hidden = true; // the card has its own song
    else document.querySelector('audio')?.play().then(() => { music.textContent = music.dataset.stop; }).catch(() => {});
    setTimeout(() => { letter.classList.add('gone'); document.documentElement.classList.remove('shut'); begin(); }, matchMedia('(prefers-reduced-motion:reduce)').matches ? 0 : 900);
    setTimeout(() => { letter.hidden = true; }, 1700);
  }, { once: true });
}
const music = document.getElementById('music'), sound = document.querySelector('audio');
music?.addEventListener('click', async () => {
  try { sound.paused ? await sound.play() : sound.pause(); } catch { return; }
  music.textContent = sound.paused ? music.dataset.play : music.dataset.stop;
});
const people = document.getElementById('people');
const look = () => { if (people) people.hidden = document.querySelector('[name=answer]:checked')?.value === 'no'; };
document.querySelectorAll('[name=answer]').forEach(e => e.addEventListener('change', look));
look();
