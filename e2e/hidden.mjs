// Lists hidden from a profile (a kid's or a grown-up's), in the browser. A desktop (Chromium,
// 1280 wide) and an iPhone (WebKit, 390 wide), against the family
// e2e_serve_test.go seeds with E2E_HIDDEN=1 ("family", its own profile
// the owner with PIN 1234, Ada, a grown-up, and Mia, a kid up to 10) and the
// install's list "Late night" (movies 124 and 128).
// Run with E2E_SUITE=hidden e2e/run.sh.
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { webkit, chromium, devices } = require("playwright");
const BASE = process.argv[2] || "http://127.0.0.1:8139";
const SHOTS = process.env.E2E_SHOTS || "";

let failures = 0;
let current = null;

async function step(name, fn) {
  try {
    await fn();
    console.log(`  ok   ${name}`);
  } catch (e) {
    failures += 1;
    console.log(`  FAIL ${name}: ${e.message.split("\n")[0]}`);
    if (SHOTS && current) await current.screenshot({ path: `${SHOTS}/fail-hidden-${failures}.png` }).catch(() => {});
  }
}

function expect(cond, message) {
  if (!cond) throw new Error(message);
}

const shot = async (page, file) => {
  if (SHOTS) {
    await page.waitForTimeout(350); // the toast and the posters settle
    await page.screenshot({ path: `${SHOTS}/${file}.png` });
  }
};

async function run(name, browserType, device) {
  console.log(`${name}:`);
  const browser = await browserType.launch();
  const ctx = await browser.newContext({ ...device, timezoneId: "Europe/Berlin" });
  const page = await ctx.newPage();
  current = page;
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // pickProfile switches with the picker (the owner's PIN when it asks).
  const pickProfile = async (who) => {
    await page.goto(`${BASE}/profile`, { waitUntil: "networkidle" });
    await page.locator("button.trow", { hasText: "Switch profile" }).click();
    await page.waitForSelector("#picker.open .ptile", { timeout: 5000 });
    await Promise.all([page.waitForNavigation({ waitUntil: "networkidle" }), (async () => {
      await page.locator("#picker .ptile", { hasText: who }).click();
      if (who === "the owner") {
        await page.waitForSelector("#picker .pin-keys", { timeout: 5000 });
        for (const k of "1234") await page.keyboard.press(k);
      }
    })()]);
  };
  // openProfile opens one profile's sheet under Profile → Profiles.
  const openProfile = async (who) => {
    await page.goto(`${BASE}/profile`, { waitUntil: "networkidle" });
    await page.locator("a.trow", { hasText: "Profiles" }).click();
    await page.locator(".prow", { hasText: who }).click();
    await page.waitForSelector(".sheet.open .pedit-more", { timeout: 8000 });
  };
  // setLateNight turns "Late night" on or off for one profile and saves.
  const setLateNight = async (who, on, file) => {
    await openProfile(who);
    await page.locator(".sheet.open .hidden-lists-btn").click();
    const sw = page.locator(".sheet.open .hlrow", { hasText: "Late night" }).locator(".switch");
    await sw.waitFor({ timeout: 8000 });
    expect(await sw.getAttribute("aria-checked") === String(!on), `Late night is already ${on ? "hidden" : "shown"}`);
    await sw.click();
    expect(await sw.getAttribute("aria-checked") === String(on), "the switch didn't turn");
    if (file) await shot(page, file);
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().includes("/hidden-lists") && r.request().method() === "PUT"),
      page.locator(".sheet.open .btn-request", { hasText: "Save" }).click(),
    ]);
    expect(res.status() === 200, `saving answered ${res.status()}`);
  };
  // lateNightGone says whether the profile in use meets "Late night": gone from
  // its Lists and movie 124 refused by address.
  const lateNightGone = async () => {
    await page.goto(`${BASE}/lists`, { waitUntil: "networkidle" });
    await page.waitForTimeout(500);
    const onLists = (await page.locator("#view").innerText()).includes("Late night");
    await page.goto(`${BASE}/title/movie/124`, { waitUntil: "networkidle" });
    await page.waitForSelector(".d-title, h1, .err-box, .d-error, .empty", { timeout: 8000 });
    const refused = (await page.locator("body").innerText()).includes("Not available on this profile");
    expect(onLists === !refused, `Lists ${onLists ? "shows" : "hides"} Late night but movie 124 is ${refused ? "refused" : "open"}`);
    return refused;
  };
  // homeKeys is every title key on Home.
  const homeKeys = async () => {
    await page.goto(`${BASE}/`, { waitUntil: "networkidle" });
    await page.waitForSelector("section.row .card", { timeout: 15000 });
    return page.locator("[data-key]").evaluateAll((els) => els.map((e) => e.dataset.key));
  };

  await step("sign in on the owner's profile", async () => {
    await page.goto(`${BASE}/signin`, { waitUntil: "networkidle" });
    await page.fill("#username", "family");
    await page.fill("#password", "family night 2026");
    await Promise.all([page.waitForNavigation({ waitUntil: "networkidle" }), page.click("button[type=submit]")]);
    await page.waitForSelector("#picker.open .ptile", { timeout: 10000 });
    // Signing in lands on the account's own profile: picking it asks no PIN.
    await page.locator("#picker .ptile", { hasText: "the owner" }).click();
    await page.waitForSelector("#picker", { state: "detached", timeout: 10000 });
  });

  await step("hide Late night from Mia, a kid", async () => {
    await setLateNight("Mia", true, `${name}-hidden-lists`);
  });

  await step("on Mia's profile the list and its titles are gone, even by address", async () => {
    await pickProfile("Mia");
    const keys = await homeKeys();
    expect(keys.length > 0 && !keys.includes("movie:124") && !keys.includes("movie:128"), `Mia's Home shows ${keys.filter((k) => k === "movie:124" || k === "movie:128")}`);
    await shot(page, `${name}-mia-home`);
    await page.goto(`${BASE}/lists`, { waitUntil: "networkidle" });
    await page.waitForTimeout(500);
    expect(!(await page.locator("#view").innerText()).includes("Late night"), "Late night is on Mia's Lists");
    await page.goto(`${BASE}/title/movie/124`, { waitUntil: "networkidle" });
    await page.waitForSelector(".err-box, .d-error, .empty", { timeout: 8000 });
    expect((await page.locator("body").innerText()).includes("Not available on this profile"), "movie 124 opened on Mia's profile");
    await shot(page, `${name}-mia-hidden-title`);
  });

  await step("Ada, a grown-up hiding nothing, still has the list and its titles", async () => {
    await pickProfile("Ada");
    expect(!(await lateNightGone()), "Late night hidden from Ada");
  });

  await step("hide it from Ada, a grown-up, too: gone from her profile", async () => {
    await pickProfile("the owner");
    await setLateNight("Ada", true, `${name}-ada-hidden-lists`);
    await pickProfile("Ada");
    const keys = await homeKeys();
    expect(!keys.includes("movie:124") && !keys.includes("movie:128"), "Ada's Home shows Late night's titles");
    expect(await lateNightGone(), "Late night still on Ada's profile");
    await shot(page, `${name}-ada-hidden-title`);
  });

  await step("the owner, who hides nothing, keeps the list and its titles", async () => {
    await pickProfile("the owner");
    expect(!(await lateNightGone()), "Late night hidden from the owner");
  });

  await step("showing it again brings the titles back to Mia and Ada", async () => {
    await setLateNight("Mia", false);
    await setLateNight("Ada", false);
    for (const who of ["Mia", "Ada"]) {
      await pickProfile(who);
      expect(!(await lateNightGone()), `still hidden from ${who}`);
    }
    await pickProfile("the owner");
  });

  await step("no horizontal scroll and no script errors", async () => {
    for (const path of ["/profile", "/lists"]) {
      await page.goto(`${BASE}${path}`, { waitUntil: "networkidle" });
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      expect(wide <= 0, `${path} is ${wide}px wider than the screen`);
    }
    expect(errors.length === 0, errors.join(" | "));
  });
  await browser.close();
}

await run("desktop", chromium, { viewport: { width: 1280, height: 800 } });
await run("phone", webkit, devices["iPhone 13"]);
console.log(failures ? `${failures} FAILED` : "all passed");
process.exit(failures ? 1 : 0);
