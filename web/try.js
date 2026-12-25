// A small task for each test: one person does not notice it, a program that wants thousands of links does.
// SHA-256 for one block, crypto.subtle does not work on http pages of a phone.
const K = new Uint32Array(64), H = new Uint32Array(8);
for (let n = 2, i = 0; i < 64; n++) {
  let prime = true;
  for (let d = 2; d * d <= n; d++) if (n % d === 0) prime = false;
  if (!prime) continue;
  const bits = root => Math.floor((root - Math.floor(root)) * 2 ** 32);
  if (i < 8) H[i] = bits(Math.sqrt(n));
  K[i++] = bits(Math.cbrt(n));
}
const w = new Uint32Array(64);
function first(text) {
  w.fill(0);
  for (let i = 0; i < text.length; i++) w[i >> 2] |= text.charCodeAt(i) << (24 - (i & 3) * 8);
  w[text.length >> 2] |= 0x80 << (24 - (text.length & 3) * 8);
  w[15] = text.length * 8;
  for (let i = 16; i < 64; i++) {
    const a = w[i - 15], b = w[i - 2];
    w[i] = w[i - 16] + ((a >>> 7 | a << 25) ^ (a >>> 18 | a << 14) ^ a >>> 3) + w[i - 7] + ((b >>> 17 | b << 15) ^ (b >>> 19 | b << 13) ^ b >>> 10);
  }
  let [a, b, c, d, e, f, g, h] = H;
  for (let i = 0; i < 64; i++) {
    const x = h + ((e >>> 6 | e << 26) ^ (e >>> 11 | e << 21) ^ (e >>> 25 | e << 7)) + (e & f ^ ~e & g) + K[i] + w[i] | 0;
    const y = ((a >>> 2 | a << 30) ^ (a >>> 13 | a << 19) ^ (a >>> 22 | a << 10)) + (a & b ^ a & c ^ b & c) | 0;
    h = g; g = f; f = e; e = d + x | 0; d = c; c = b; b = a; a = x + y | 0;
  }
  return H[0] + a >>> 0;
}
const form = document.getElementById('try'), most = 2 ** (32 - form.dataset.bits);
form.addEventListener('submit', event => {
  event.preventDefault();
  const button = form.querySelector('button'), wait = document.getElementById('wait');
  if (button.disabled) return;
  button.disabled = true; wait.textContent = 'One moment…';
  let n = 0;
  const step = () => {
    for (const end = n + 20000; n < end; n++) if (first(form.dataset.work + n) < most) { form.elements.answer.value = n; form.submit(); return; }
    setTimeout(step);
  };
  step();
});
addEventListener('pageshow', event => { if (event.persisted) location.reload(); });
