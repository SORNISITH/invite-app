const music = document.getElementById('music'), sound = document.querySelector('audio');
music?.addEventListener('click', async () => {
  try { sound.paused ? await sound.play() : sound.pause(); } catch { return; }
  music.textContent = sound.paused ? music.dataset.play : music.dataset.stop;
});
const people = document.getElementById('people');
const look = () => { if (people) people.hidden = document.querySelector('[name=answer]:checked')?.value === 'no'; };
document.querySelectorAll('[name=answer]').forEach(e => e.addEventListener('change', look));
look();
