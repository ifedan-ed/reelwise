// "Save offline": the rules of the saved copies (src/lib/saves/logic.ts).
const { test } = require('node:test');
const assert = require('node:assert/strict');
const load = () => import('../src/lib/saves/logic.ts');

const watch = (over) => ({
  title: 'Film', duration_s: 7200, url: '/api/v1/stream/T/stream.mkv', audio_index: 1,
  audio: [{ index: 1, label: 'English' }, { index: 2, label: 'German' }],
  subtitles: [{ index: 3, label: 'English', kind: 'text', url: '/s/3.vtt', external: false }, { index: 4, label: 'PGS', kind: 'image', url: null, external: false },
    { index: 9, label: 'French', kind: 'ass', url: '/s/9.ass?name=a', external: true }],
  online_subtitles: [{ id: 7, label: 'Spanish', kind: 'text', url: '/s/o7.vtt', can_remove: true }],
  segments: [{ kind: 'intro', start_s: 0, end_s: 60 }, { kind: 'credits', start_s: 6900.7, end_s: 7200 }],
  qualities: [{ id: '720p', bitrate: 3_000_000 }, { id: '480p', bitrate: 1_000_000 }], subtitle_search: true, ...over,
});
const file = { media: 'movie', tmdbId: 603, season: null, episode: null };

test('each profile sees its own copies only', async () => {
  const s = await load();
  const a = s.ownerPrefix('https://movies.example', 1), b = s.ownerPrefix('https://movies.example', 11);
  assert.match(s.saveId(a, { ...file, media: 'tv', season: 1, episode: 2 }), /^[A-Za-z0-9._-]+$/);
  const files = [s.saveId(a, file), s.saveId(b, file)].map((id) => ({ id, meta: '{"title":"x"}', place: null }));
  assert.deepEqual(s.parseSaved(files, a).map((f) => f.id), [files[0].id]);
  assert.deepEqual(s.parseSaved([{ id: `${a}movie-1`, meta: '{"tit', place: null }], a), []);
});

test('the file itself keeps its own tracks; subtitles beside it are fetched', async () => {
  const s = await load();
  const out = { parts: 0, size_bytes: 5e9, watch: watch() };
  assert.equal(s.endingOf(out), 'mkv');
  const extras = s.extrasOf(out);
  assert.deepEqual(Object.keys(extras), ['sub-9.ass', 'sub-o7.vtt']);
  const w = s.localWatch({ meta: { watch: out.watch, extras }, files: ['/d/0.mkv'], path: '/d', parts: 0, names: ['sub-9.ass'] });
  assert.equal(w.url, '/d/0.mkv');
  assert.deepEqual(w.subtitles.map((t) => [t.index, t.url]), [[3, null], [4, null], [9, '/d/sub-9.ass']]);
  assert.deepEqual(w.online_subtitles, []);
  assert.equal(w.audio.length, 2);
  assert.equal(w.subtitle_search, false);
});

test('a converted copy plays its parts as one, with every subtitle beside it', async () => {
  const s = await load();
  const out = { parts: 2, size_bytes: 5e9, watch: watch({ url: '/x/main.m3u8' }) };
  assert.equal(s.endingOf(out), 'mp4');
  const extras = s.extrasOf(out);
  assert.deepEqual(Object.keys(extras), ['sub-3.vtt', 'sub-9.ass', 'sub-o7.vtt']);
  const w = s.localWatch({ meta: { watch: out.watch, extras }, files: ['/d/0.mp4', '/d/1.mp4'], path: '/d', parts: 2, names: Object.keys(extras) });
  assert.equal(w.url, 'lavf://concat:/d/0.mp4|/d/1.mp4');
  assert.deepEqual(w.subtitles.map((t) => t.index), [3, 9]);
  assert.equal(w.online_subtitles[0].url, '/d/sub-o7.vtt');
  assert.deepEqual(w.audio.map((a) => a.index), [1]);
  assert.deepEqual(s.missing({ meta: { poster: '/p.jpg', extras }, names: ['sub-3.vtt'] }), ['poster.jpg', 'sub-9.ass', 'sub-o7.vtt']);
});

test('the newer place wins', async () => {
  const s = await load();
  const own = { position: 100, at: '2026-12-27T10:00:00.000Z' };
  assert.equal(s.placeToStart(own, null), 100);
  assert.equal(s.placeToStart(own, { position_s: 0, at: null }), 100);
  assert.equal(s.placeToStart(own, { position_s: 900, at: '2026-12-27T11:00:00Z' }), 900);
  assert.equal(s.placeToStart(own, { position_s: 900, at: '2026-12-27T09:00:00Z' }), 100);
  assert.equal(s.placeToStart(null, { position_s: 900, at: '2026-12-27T09:00:00Z' }), 900);
  assert.equal(s.placeToStart(null, null), 0);
});

test('watched as the server counts it', async () => {
  const s = await load();
  assert.equal(s.creditsOf(watch()), 6900);
  assert.equal(s.watchedAtEnd(6900, 7200, 6900), true);
  assert.equal(s.watchedAtEnd(6480, 7200, 0), true);
  assert.equal(s.watchedAtEnd(6000, 7200, 0), false);
  assert.equal(s.watchedAtEnd(100, 7200, 60), false);
  assert.notEqual(s.newViewing(), s.newViewing());
  assert.match(s.newViewing(), /^[A-Za-z0-9-]{8,40}$/);
});

test('sizes and progress', async () => {
  const s = await load();
  const c = s.choices({ size_bytes: 1e9, watch: watch() });
  assert.deepEqual(c.map((x) => [x.quality, x.size]), [[null, 1e9], ['720p', 1e9], ['480p', 9e8]]);
  assert.equal(s.bytes(1.234e9), '1.2 GB');
  assert.equal(s.bytes(4.2e7), '42 MB');
  assert.equal(s.percent({ state: 'running', parts: 4, next: 1, bytes: 5, meta: { size: 0 } }), 25);
  assert.equal(s.percent({ state: 'running', parts: 0, next: 0, bytes: 5e8, meta: { size: 1e9 } }), 50);
  assert.equal(s.stateText({ state: 'running', waiting: 'wifi', parts: 4, next: 1, meta: {} }), 'Waiting for Wi-Fi · 25%');
});
