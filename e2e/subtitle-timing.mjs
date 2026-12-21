// Exercise the web player's timing with two files sharing a track number,
// and two downloaded tracks changed inside one save interval.
import assert from "node:assert/strict";

export async function perEpisode(page) {
  const values = await page.evaluate(async () => {
    const { Player } = await import("/static/js/player/player.js");
    const open = (episode) => {
      const p = new Player(null, { media: "tv", tmdbId: 1399, season: 1, episode });
      p.info = { subtitles: [{ index: 3 }] };
      p.sub = 3;
      p.subs = { setDelay(seconds) { this.delay = seconds; } };
      p.useDelay(p.info.subtitles[0]);
      return p;
    };
    localStorage.setItem("mn:subdelay:tv:1399:3", "2");
    const first = open(1);
    const inherited = first.subs.delay;
    first.setDelay(1);
    const second = open(2);
    const start = second.subs.delay;
    second.setDelay(-0.5);
    const reopened = open(1);
    const kept = reopened.subs.delay;
    reopened.setDelay(0);
    const other = open(2).subs.delay;
    second.setDelay(0);
    return [inherited, start, kept, other];
  });
  assert.deepEqual(values, [2, 0, 1, -0.5]);
}

export async function rapidChanges(page) {
  const pattern = /\/api\/v1\/subtitles\/9100[12]\/delay$/;
  const calls = [];
  const save = async (route) => {
    const request = route.request();
    calls.push([Number(request.url().split("/").at(-2)), request.postDataJSON().delay_s]);
    await route.fulfill({ json: { ok: true } });
  };
  await page.route(pattern, save);
  try {
    await page.evaluate(async () => {
      const { OnlineSubs } = await import("/static/js/player/online.js");
      const online = new OnlineSubs({ info: { subtitles: [] } });
      const first = { online: { id: 91001 } };
      const next = { online: { id: 91002 } };
      online.saveDelay(first, 0.5);
      online.saveDelay(first, 1);
      online.saveDelay(next, -1.5);
    });
    // The changes to the first file collapse into one save after 600 ms.
    for (let tries = 0; calls.length < 2 && tries < 40; tries++) await page.waitForTimeout(50);
    assert.deepEqual(calls.sort(([a], [b]) => a - b), [[91001, 1], [91002, -1.5]]);
  } finally {
    await page.unroute(pattern, save);
  }
}

export async function leavePlayer(page) {
  const result = await page.evaluate(async () => {
    const { Player } = await import("/static/js/player/player.js");
    const { OnlineSubs } = await import("/static/js/player/online.js");
    const calls = [];
    const realFetch = window.fetch;
    window.fetch = async (url, opts) => {
      if (!String(url).startsWith("/api/v1/subtitles/9100")) return realFetch(url, opts);
      calls.push([opts.method, String(url), opts.body ? JSON.parse(opts.body).delay_s : null, opts.keepalive]);
      return Response.json({ ok: true });
    };
    try {
      const p = new Player(document.createElement("div"), { media: "movie", tmdbId: 603 });
      p.info = { subtitles: [], online_subtitles: [{ id: 91001, delay_s: 0 }, { id: 91002, delay_s: 0 }] };
      p.online = new OnlineSubs(p);
      p.subs = { setDelay(seconds) { this.delay = seconds; } };
      p.menuEl = { hidden: true };
      p.sub = "o91001";
      p.setDelay(600.5);
      const first = p.subs.delay;
      p.sub = "o91002";
      p.setDelay(-600.5);
      p.online.sync(p.info);
      const refreshed = p.info.subtitles[1].online.delay;
      await p.online.remove(p.info.subtitles[0]);
      p.destroy();
      p.destroy();
      return { first, refreshed, calls, pending: p.online.pending.size };
    } finally {
      window.fetch = realFetch;
    }
  });
  assert.deepEqual(result, {
    first: 600, refreshed: -600, pending: 0,
    calls: [
      ["DELETE", "/api/v1/subtitles/91001", null, false],
      ["PUT", "/api/v1/subtitles/91002/delay", -600, true],
    ],
  });
}
