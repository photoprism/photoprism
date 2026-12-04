import { ClientFunction, RequestMock, Selector } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Album from "../page-model/album";
import Page from "../page-model/page";
import Toolbar from "../page-model/toolbar";
import { helperBeforeFixture, helperBeforeEach, helperAfterEach } from "../page-model/helpers";

fixture`Test album search header`
  .page`${testcafeconfig.url}`
  .before(helperBeforeFixture)
  .beforeEach(helperBeforeEach)
  .afterEach(helperAfterEach);

const album = new Album();
const page = new Page();
const toolbar = new Toolbar();

test.meta("testID", "albums-search-002").meta({ type: "short", mode: "public" })("Common: Sort by title and date within an album", async (t) => {
  const cat = "Albums / 2015";
  const tower = "Tower / Cilaos / 2015";
  const titles = page.cardTitle.filterVisible();

  await album.openCollection("albums", "Holiday");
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

fixture`Test album cover contrast`.page`${testcafeconfig.url}`;

// coverStyleNumber reads a numeric CSS property from a cover region.
const coverStyleNumber = ClientFunction((selector, property) =>
  Number(getComputedStyle(document.querySelector(selector)).getPropertyValue(property))
);

// scrimDeficit reads how much of the sampled black scrim is missing in the browser.
const scrimDeficit = ClientFunction((selector, shadeProperty) => {
  const element = document.querySelector(selector);
  const scrim = getComputedStyle(element, "::before");
  const color = scrim.backgroundColor.match(/^rgba?\((\d+), (\d+), (\d+)(?:, ([\d.]+))?\)$/);
  const alpha = color && color.slice(1, 4).every((channel) => channel === "0") ? Number(color[4] ?? 1) : 0;
  return Number(getComputedStyle(element).getPropertyValue(shadeProperty)) - alpha * Number(scrim.opacity);
});

const albumHeader = Selector(".p-album-header");
const coverToolbar = toolbar.albumCoverToolbar;

test.meta("testID", "albums-search-006").meta({ type: "short", mode: "public" })("Common: Apply the sampled scrims to a bright cover throughout collapse", async (t) => {
  const brightCover = RequestMock()
    .onRequestTo(/\/fit_1280(?:\?|$)/)
    .respond(
      '<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="#f5f5f5"/></svg>',
      200,
      { "content-type": "image/svg+xml" }
    );
  await t.addRequestHooks(brightCover);
  await album.openCollection("folders", "Images");
  await t.expect(album.headerCover.loaded).ok();
  await t.expect(coverStyleNumber(".p-album-header", "--album-cover-shade")).eql(0.52);
  await t.expect(coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0.52);
  await t.expect(scrimDeficit(".album-header-copy", "--album-cover-shade")).lte(0, "Caption must apply its full sampled shade");
  await t.expect(scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar must apply its full sampled shade");

  const headerBottom = (await albumHeader.boundingClientRect).bottom;
  const toolbarBottom = (await coverToolbar.boundingClientRect).bottom;
  await t.scrollBy(0, Math.round(headerBottom - toolbarBottom - 150));
  await t.expect(coverStyleNumber(".album-toolbar--cover", "--album-toolbar-opacity")).within(0.35, 0.65);
  await t.expect(scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar shade must persist during collapse");
});
