const test = require('node:test');
const assert = require('node:assert/strict');

test('an example in the address field stays a hint on a fresh install', async () => {
  const { initialAddress, normalizeServer } = await import('../src/lib/serverAddress.ts');
  for (const previous of [undefined, null, '', '  ', 'https://movienight.example.com', 'movienight.example.com/']) {
    assert.equal(initialAddress(previous), '');
    assert.equal(normalizeServer(initialAddress(previous)), '');
  }
});

test('returning users retain their server, including its port and path', async () => {
  const { initialAddress, normalizeServer } = await import('../src/lib/serverAddress.ts');
  assert.equal(initialAddress('https://video.example.org:8443/films'), 'https://video.example.org:8443/films');
  assert.equal(normalizeServer('  film.example.org/  '), 'https://film.example.org');
  assert.equal(normalizeServer('http://127.0.0.1:18149/'), 'http://127.0.0.1:18149');
});
