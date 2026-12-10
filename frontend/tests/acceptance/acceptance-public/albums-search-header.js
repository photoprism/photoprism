import { randomBytes } from "node:crypto";
import { ClientFunction, RequestMock } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Album from "../page-model/album";
import Notifies from "../page-model/notifications";
import Page from "../page-model/page";
import Toolbar from "../page-model/toolbar";
import { createCoverFixture, helperBeforeFixture, helperBeforeEach, helperAfterEach } from "../page-model/helpers";

fixture`Test album search header`
  .page`${testcafeconfig.url}`
  .before(helperBeforeFixture)
  .beforeEach(helperBeforeEach)
  .afterEach(helperAfterEach);

const album = new Album();
const notifies = new Notifies();
const page = new Page();
const toolbar = new Toolbar();

// albumActionLayout reads the rendered sizes and gaps of the album toolbar actions, counting the view toggle group as one action.
const albumActionLayout = ClientFunction(() => {
  const actions = Array.from(document.querySelectorAll(".album-toolbar-actions > *"))
    .filter((action) => action.getClientRects().length)
    .map((action) => ({ group: action.matches(".v-btn-toggle"), rect: (action.matches(".v-btn, .v-btn-toggle") ? action : action.querySelector(".v-btn")).getBoundingClientRect() }));
  const buttons = actions.filter(({ group }) => !group);
  return {
    sizes: buttons.map(({ rect }) => [rect.width, rect.height]),
    gaps: actions.slice(1).map(({ rect }, index) => rect.left - actions[index].rect.right),
  };
});

test.meta("testID", "albums-search-002").meta({ type: "short", mode: "public" })("Common: Sort by title and date within an album", async (t) => {
  const cat = "Albums / 2015";
  const tower = "Tower / Cilaos / 2015";
  const titles = page.cardTitle.filterVisible();

  await album.openCollection("albums", "Holiday");
  const { sizes, gaps } = await albumActionLayout();
  await t.expect(sizes.length).gte(3).expect(sizes.every(([width, height]) => width === sizes[0][0] && height === sizes[0][1])).ok();
  await t.expect(gaps.every((gap) => gap > 0 && Math.abs(gap - gaps[0]) <= 1)).ok();
  await toolbar.selectSort("title", { direction: "default" });
  await toolbar.expectSort("Sort Order: Title ↓");
  await t.expect(titles.nth(0).innerText).eql(cat).expect(titles.nth(1).innerText).eql(tower);
  await toolbar.selectSort("title", { direction: "reversed" });
  await toolbar.expectSort("Sort Order: Title ↑");
  await t.expect(titles.nth(0).innerText).eql(tower).expect(titles.nth(1).innerText).eql(cat);
  await toolbar.selectSort("newest", { direction: "default" });
  await toolbar.expectSort("Sort Order: Newest ↓");
  await t.expect(titles.nth(0).innerText).eql(cat).expect(titles.nth(1).innerText).eql(tower);
  await toolbar.selectSort("newest", { direction: "reversed" });
  await toolbar.expectSort("Sort Order: Newest ↑");
  await t.expect(titles.nth(0).innerText).eql(tower).expect(titles.nth(1).innerText).eql(cat);
});

// albumPath returns the path of the album page without its query.
const albumPath = ClientFunction(() => window.location.pathname);

test.meta("testID", "albums-search-009").meta({ type: "short", mode: "public" })(
  "Common: Sort an album by its stored order and by URL orders with and without a suffix",
  async (t) => {
    const cat = "Albums / 2015";
    const tower = "Tower / Cilaos / 2015";
    const titles = page.cardTitle.filterVisible();

    // Holiday stores the legacy order "oldest", which is Newest with the up arrow: the oldest picture first.
    await album.openCollection("albums", "Holiday");
    await toolbar.expectSort("Sort Order: Newest \u2191");
    await t.expect(titles.nth(0).innerText).eql(tower).expect(titles.nth(1).innerText).eql(cat);

    const path = await albumPath();
    for (const [query, label, first] of [
      ["order=title", "Title \u2193", cat],
      ["order=title-asc", "Title \u2193", cat],
      ["order=title-desc", "Title \u2191", tower],
      ["order=title&reverse=true", "Title \u2191", tower],
      ["order=newest", "Newest \u2193", cat],
      ["order=newest-desc", "Newest \u2191", tower],
      ["order=oldest", "Newest \u2191", tower],
      ["order=newest&reverse=true", "Newest \u2191", tower],
      ["reverse=true", "Newest \u2193", cat],
    ]) {
      await toolbar.openUrl(`${path}?${query}`);
      await toolbar.expectSort(`Sort Order: ${label}`);
      await t.expect(titles.nth(0).innerText).eql(first, query);
    }

    // File Size sorts the largest first by default, which its up arrow shows; the down arrow lists the smallest first.
    await toolbar.selectSort("size", { direction: "default" });
    await toolbar.expectSort("Sort Order: File Size \u2191");
    await t.expect(titles.nth(0).innerText).eql(cat);
    await toolbar.selectSort("size", { direction: "reversed" });
    await toolbar.expectSort("Sort Order: File Size \u2193");
    await t.expect(titles.nth(0).innerText).eql(tower);
  }
);

fixture`Test album cover contrast`
  .page`${testcafeconfig.url}`
  .before(helperBeforeFixture)
  .beforeEach(helperBeforeEach)
  .afterEach(async (t) => {
    try {
      if (t.ctx.coverViewport) {
        const { width, height } = t.ctx.coverViewport;
        await t.resizeWindow(width, height);
      }
    } finally {
      await helperAfterEach(t);
    }
  });

// coverStyleNumber reads a numeric CSS property from a cover region.
const coverStyleNumber = ClientFunction((selector, property) =>
  Number(getComputedStyle(document.querySelector(selector)).getPropertyValue(property))
);

// scrimDeficit reads how much of the sampled black scrim is missing in the browser, from the solid
// first stop of its gradient, which is the part behind the text.
const scrimDeficit = ClientFunction((selector, shadeProperty) => {
  const element = document.querySelector(selector);
  const scrim = getComputedStyle(element, "::before");
  const color = scrim.backgroundImage.match(/rgba?\((\d+), (\d+), (\d+)(?:, ([\d.]+))?\)/);
  const alpha = color && color.slice(1, 4).every((channel) => channel === "0") ? Number(color[4] ?? 1) : 0;
  return Number(getComputedStyle(element).getPropertyValue(shadeProperty)) - alpha * Number(scrim.opacity);
});

// toolbarBlend reads how far the cover scrim of the toolbar has handed over to its glass layer.
const toolbarBlend = ClientFunction(() => {
  const form = document.querySelector(".p-album-toolbar");
  const bar = form.querySelector(".album-toolbar--cover");
  return {
    progress: Number(getComputedStyle(form).getPropertyValue("--album-toolbar-opacity")),
    glass: Number(getComputedStyle(form, "::before").opacity),
    scrim: bar ? Number(getComputedStyle(bar, "::before").opacity) : 0,
  };
});

// expectToolbarBlend checks that the glass follows the collapse and the scrim hands over to it only in the last 30%.
async function expectToolbarBlend(t) {
  const { progress, glass, scrim } = await toolbarBlend();
  const handover = Math.min(1, Math.max(0, (progress - 0.7) / 0.3));
  await t.expect(glass).within(progress - 0.01, progress + 0.01, "Glass must follow the collapse");
  await t.expect(scrim).within(0.99 - handover, 1.01 - handover, "Scrim must fade out only once the glass dominates");
}

// openMockCover opens a scrollable album with a fresh thumbnail URL for each test.
async function openMockCover(t, fill) {
  const hash = randomBytes(20).toString("hex");
  const photoUids = ["pqmxlr13cfrqetk8", "pqmxlr12pi8arvey", "pqmxlr23mv73aj2f", "pqmxlr214fgxt1as", "pqmxlr21zjj8qdq6", "pqmxlr2336sct5nc"];
  const uid = await createCoverFixture(t, `Album Contrast ${Date.now()}`, photoUids, hash);
  const cover = RequestMock()
    .onRequestTo(new RegExp(`/t/${hash}/[^/]+/cover(?:\\?|$)`))
    .respond(
      `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="${fill}"/></svg>`,
      200,
      { "content-type": "image/svg+xml", "cache-control": "no-store" }
    );
  t.ctx.coverViewport = await t.eval(() => ({ width: window.innerWidth, height: window.innerHeight }));
  await t.resizeWindow(900, 550);
  await t.addRequestHooks(cover);
  await toolbar.openUrl(`/library/albums/${uid}/view?view=cards`);
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/t/${hash}/`).expect(album.headerCover.loaded).ok();
  await t.expect(page.cardTitle.count).eql(photoUids.length);
}

// scrollToCoverMidpoint moves the toolbar halfway through its cover transition.
async function scrollToCoverMidpoint(t) {
  await t.eval(() => {
    const headerBottom = document.querySelector(".p-album-header").getBoundingClientRect().bottom;
    const toolbarHeight = document.querySelector(".album-toolbar--cover").offsetHeight;
    // The toolbar sticks to the viewport top once the app bar scrolls away.
    document.scrollingElement.scrollTop += Math.round(headerBottom - toolbarHeight - 115);
  });
  await t.expect(coverStyleNumber(".album-toolbar--cover", "--album-toolbar-opacity")).within(0.35, 0.65);
}

test.meta("testID", "albums-search-006").meta({ type: "short", mode: "public" })("Common: Apply the sampled scrims to a bright cover throughout collapse", async (t) => {
  await openMockCover(t, "#f5f5f5");
  // The fixture album has no description, so its title only needs the contrast for large text.
  await t.expect(coverStyleNumber(".p-album-header", "--album-cover-shade")).eql(0.4);
  await t.expect(coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0.52);
  await t.expect(scrimDeficit(".album-header-copy", "--album-cover-shade")).lte(0, "Caption must apply its full sampled shade");
  await t.expect(scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar must apply its full sampled shade");

  await scrollToCoverMidpoint(t);
  await t.expect(scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar shade must persist during collapse");
  await expectToolbarBlend(t);
});

test.meta("testID", "albums-search-007").meta({ type: "short", mode: "public" })("Common: Apply the default toolbar scrim when a dark cover collapses", async (t) => {
  await openMockCover(t, "#222");
  await t.expect(coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0);

  await scrollToCoverMidpoint(t);
  await t.expect(coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0.54);
  await t.expect(scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar must apply the default scrim during collapse");
  await expectToolbarBlend(t);
});

// coverRatio reads the natural aspect ratio of the loaded header image.
const coverRatio = ClientFunction(() => {
  const image = document.querySelector(".album-header-image");
  return image.naturalWidth / image.naturalHeight;
});

test.meta("testID", "albums-search-008").meta({ type: "short", mode: "public" })("Common: Show wide covers without an assigned cover file", async (t) => {
  const moments = await t.request({ url: `${testcafeconfig.api}albums?count=1&type=moment`, method: "get" });
  await t.expect(moments.status).eql(200).expect(moments.body.length).eql(1).expect(moments.body[0].Thumb).eql("");
  const moment = moments.body[0].UID;

  await toolbar.openUrl(`/library/moments/${moment}/view`);
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/albums/${moment}/t/`).expect(album.headerCover.getAttribute("src")).contains("/cover");
  await t.expect(album.headerCover.loaded).ok();
  await t.expect(coverRatio()).within(2.9, 3.1);

  const created = await t.request({ url: `${testcafeconfig.api}albums`, method: "post", body: { Title: `Album Without Pictures ${Date.now()}` } });
  await t.expect(created.status).eql(201);
  t.ctx.testChanges.removeAlbums.push({ uid: created.body.UID });

  // The translucent placeholder is sampled over the dark theme background, so it needs less than the default shade.
  await toolbar.openUrl(`/library/albums/${created.body.UID}/view`);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/albums/${created.body.UID}/t/`).expect(album.headerCover.loaded).ok();
  await t.expect(coverRatio()).within(2.9, 3.1);
  await t.expect(coverStyleNumber(".p-album-header", "--album-cover-shade")).lt(0.54);
});
