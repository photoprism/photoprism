import { ClientFunction, Selector } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Album from "../page-model/album";
import AlbumDialog from "../page-model/dialog-album";
import { deleteCreatedAlbums, getAlbumUids, seedLegacySort } from "../page-model/helpers";
import Menu from "../page-model/menu";
import Page from "../page-model/page";
import Photo from "../page-model/photo";
import Toolbar from "../page-model/toolbar";

const menu = new Menu();
const album = new Album();
const albumDialog = new AlbumDialog();
const page = new Page();
const photo = new Photo();
const toolbar = new Toolbar();
const photoSearch = "name:albums-002*";
const fixtureAlbums = ["Christmas", "Garden", "Holiday"];
const fixtureMoments = ["Nature & Landscape", "France 2017", "Greece 2019"];
const labelTitle = Selector("div.is-label .meta-title", { timeout: 7000 });
const labelSorts = [
  ["slug", "Name", "Beach"],
  ["count", "Photo Count", "People"],
  ["relevance", "Relevance", "Cat"],
];

const locationSearch = ClientFunction(() => window.location.search);

// albumByTitle returns the album with the given title from the API.
async function albumByTitle(t, title) {
  const response = await t.request({ url: `${testcafeconfig.api}albums?count=1000&type=album&q=${encodeURIComponent(title)}`, method: "get" });
  await t.expect(response.status).eql(200);
  return response.body.find((item) => item.Title === title);
}

// setAlbumOrder stores a sort order for an album through the API.
async function setAlbumOrder(t, uid, order) {
  const response = await t.request({ url: `${testcafeconfig.api}albums/${uid}`, method: "put", body: { Order: order } });
  await t.expect(response.status).eql(200);
}

// labelNames returns the names of the labels the API lists for an order and direction.
async function labelNames(t, order, reverse) {
  const response = await t.request({ url: `${testcafeconfig.api}labels?count=60&order=${order}${reverse ? "&reverse=true" : ""}`, method: "get" });
  await t.expect(response.status).eql(200).expect(response.body.length).gt(0);
  return response.body.map((label) => label.Name);
}

// visibleLabelNames returns the names of the label cards in page order.
async function visibleLabelNames() {
  const names = [];
  const count = await labelTitle.count;
  for (let index = 0; index < count; index++) {
    names.push(await labelTitle.nth(index).innerText);
  }
  return names;
}

fixture`Test photo and album sorting`.page`${testcafeconfig.url}`;

test.meta("testID", "sorting-001").meta({ type: "short", mode: "public" })(
  "Common: Reverse photo dates in both directions and retain the preference",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search(photoSearch);
    await toolbar.selectSort("newest", { direction: "default", search: false });
    await t.expect(page.cardTitle.nth(0).innerText).eql("Albums / 2015");

    await toolbar.selectSort("newest");
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");

    await menu.openPage("videos");
    await toolbar.search("name:Gopher|panorama_video_360");
    await toolbar.selectSort("size", { direction: "reversed" });
    await toolbar.expectSort("Sort Order: File Size ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Website / Berlin / 2020");

    await menu.openPage("browse");
    await toolbar.search(photoSearch);
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");

    await toolbar.selectSort("newest");
    await toolbar.expectSort("Sort Order: Newest ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Albums / 2015");
  }
);

test.meta("testID", "sorting-002").meta({ type: "short", mode: "public" })(
  "Common: Sort photos by file size and recently added in both directions",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search(photoSearch);

    await toolbar.selectSort("size", { direction: "reversed" });
    await toolbar.expectSort("Sort Order: File Size ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Tower / Cilaos / 2015");

    await toolbar.selectSort("added");
    await toolbar.expectSort("Sort Order: Recently Added ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Albums / 2015");

    await toolbar.selectSort("added");
    await toolbar.expectSort("Sort Order: Recently Added ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");
  }
);

test.meta("testID", "sorting-003").meta({ type: "short", mode: "public" })(
  "Common: Reverse album creation dates and isolate album types",
  async (t) => {
    await menu.openPage("albums");
    await toolbar.selectSort("added", { direction: "default" });
    await toolbar.expectSort("Sort Order: Recently Added ↓");
    await t.expect(page.cardTitleOrder(fixtureAlbums)).eql(["Garden", "Christmas", "Holiday"]);

    await toolbar.selectSort("added");
    await toolbar.expectSort("Sort Order: Recently Added ↑");
    await t.expect(page.cardTitleOrder(fixtureAlbums)).eql(["Holiday", "Christmas", "Garden"]);

    await menu.openPage("moments");
    await toolbar.search("201");
    await toolbar.expectSort("Sort Order: Newest ↓");
    await t.expect(page.cardTitleOrder(fixtureMoments)).eql(["Greece 2019", "France 2017"]);

    await toolbar.selectSort("newest");
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitleOrder(fixtureMoments)).eql(["France 2017", "Greece 2019"]);

    await menu.openPage("albums");
    await toolbar.expectSort("Sort Order: Recently Added ↑");
    await t.expect(page.cardTitleOrder(fixtureAlbums)).eql(["Holiday", "Christmas", "Garden"]);
  }
);

test.meta("testID", "sorting-004").meta({ type: "short", mode: "public" })(
  "Common: Clear the media type while retaining the year",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.setFilter("year", "2018");
    await toolbar.setFilter("type", "Raw");
    await t.expect(await photo.getPhotoCount("raw", 0)).gt(0);
    await t.expect(await photo.getPhotoCount("all", 0)).eql(await photo.getPhotoCount("raw", 0));

    await toolbar.openFilters();
    await t.expect(toolbar.mediaType.innerText).contains("Raw");
    await toolbar.setFilter("type", "All Media");

    await t.expect(await photo.getPhotoCount("all", 0)).gt(await photo.getPhotoCount("raw", 0));
    await t.expect(page.cardTaken.nth(0).innerText).contains("2018");
    await toolbar.openFilters();
    await t.expect(toolbar.year.innerText).contains("2018");
  }
);

test.meta("testID", "sorting-005").meta({ type: "short", mode: "public" })(
  "Common: Filter image, video, RAW, and document cards with Media Type",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);

    for (const [label, type] of [["Image", "image"], ["Video", "video"], ["Raw", "raw"], ["Document", "document"]]) {
      await toolbar.setFilter("type", label);
      const cards = await photo.getPhotoCount(type, 0);
      await t.expect(cards).gt(0, label);
      await t.expect(await photo.getPhotoCount("all", 0)).eql(cards, label);
    }
  }
);

test.meta("testID", "sorting-006").meta({ type: "short", mode: "public" })(
  "Common: Sort photos by title and file name",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search(photoSearch);
    await toolbar.selectSort("newest", { direction: "reversed" });
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");

    await toolbar.selectSort("title");
    await toolbar.expectSort("Sort Order: Title ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Albums / 2015");

    await toolbar.selectSort("name");
    await toolbar.expectSort("Sort Order: File Name ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");
  }
);

test.meta("testID", "sorting-007").meta({ type: "short", mode: "public" })(
  "Common: Sort videos by duration in both directions",
  async (t) => {
    await menu.openPage("videos");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search("name:Gopher|panorama_video_360");
    await toolbar.selectSort("newest", { direction: "reversed" });
    await t.expect(page.cardTitle.nth(0).innerText).eql("Website / Berlin / 2020");

    await toolbar.selectSort("duration");
    await toolbar.expectSort("Sort Order: Video Duration ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Panorama Video / 2020");

    await toolbar.selectSort("duration", { direction: "reversed" });
    await toolbar.expectSort("Sort Order: Video Duration ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Website / Berlin / 2020");
  }
);

test.after(deleteCreatedAlbums).meta("testID", "sorting-008").meta({ type: "short", mode: "public" })(
  "Common: Sort albums by name, recent edits, favorites, and location",
  async (t) => {
    await menu.openPage("albums");
    await toolbar.selectSort("name", { direction: "default" });
    await toolbar.expectSort("Sort Order: Name ↓");
    await t.expect(page.cardTitleOrder(fixtureAlbums)).eql(["Christmas", "Garden", "Holiday"]);

    await toolbar.selectSort("favorites");
    await toolbar.expectSort("Sort Order: Favorites ↑");
    await t.expect(page.cardTitleOrder(fixtureAlbums)).eql(["Christmas", "Holiday", "Garden"]);

    t.ctx.albumUids = await getAlbumUids(t);
    await toolbar.triggerToolbarAction("add");
    const createdAlbum = page.cardTitleNotIn(t.ctx.albumUids);
    await t.expect(createdAlbum.count).eql(1);

    const editedTitle = "Sort Fixture Edited";
    await t.click(createdAlbum)
      .typeText(albumDialog.title, editedTitle, { replace: true })
      .typeText(albumDialog.description, "Edited during the sort test")
      .click(albumDialog.dialogSave);
    await t.expect(page.cardTitle.withExactText(editedTitle).visible).ok();

    await toolbar.selectSort("name", { direction: "default" });
    await t.expect(page.cardTitleOrder([...fixtureAlbums, editedTitle])).eql(["Christmas", "Garden", "Holiday", editedTitle]);
    await toolbar.selectSort("edited");
    await toolbar.expectSort("Sort Order: Recently Edited ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql(editedTitle);

    await menu.openPage("states");
    await toolbar.selectSort("name");
    await toolbar.selectSort("place");
    await toolbar.expectSort("Sort Order: Location ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("North-West District");
  }
);

test.meta("testID", "sorting-009").meta({ type: "short", mode: "public" })(
  "Common: Reverse calendar albums by date",
  async (t) => {
    await menu.openPage("calendar");
    await toolbar.search("2020");
    await toolbar.expectSort("Sort Order: Newest ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("December 2020");

    await toolbar.selectSort("newest");
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("May 2020");
  }
);

test.meta("testID", "sorting-010").meta({ type: "short", mode: "public" })(
  "Common: Open photo links with oldest and reversed file size orders",
  async (t) => {
    await toolbar.openUrl("/library/browse?order=oldest&q=name:albums-002*&view=cards");
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");

    await toolbar.openUrl("/library/videos?order=size&reverse=true&q=name:Gopher%7Cpanorama_video_360&view=cards");
    await toolbar.expectSort("Sort Order: File Size ↓");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Website / Berlin / 2020");
  }
);

test.meta("testID", "sorting-011").meta({ type: "short", mode: "public" })(
  "Common: Restore the legacy oldest order on Search and Albums",
  async (t) => {
    await menu.openPage("moments");
    await seedLegacySort("photos.order", "photos.reverse");
    await seedLegacySort("albums.order.album", "albums.reverse.album");

    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search(photoSearch);
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");

    await menu.openPage("albums");
    await toolbar.expectSort("Sort Order: Recently Added ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Holiday");
  }
);

test.meta("testID", "sorting-012").meta({ type: "short", mode: "public" })(
  "Common: Keep moments without a year last in both directions",
  async (t) => {
    await menu.openPage("moments");
    await toolbar.expectSort("Sort Order: Newest ↓");
    await t.expect(page.cardTitleOrder(fixtureMoments)).eql(["Greece 2019", "France 2017", "Nature & Landscape"]);

    await toolbar.selectSort("newest");
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitleOrder(fixtureMoments)).eql(["France 2017", "Greece 2019", "Nature & Landscape"]);
  }
);

test.meta("testID", "sorting-013").meta({ type: "short", mode: "public" })(
  "Common: Show the read-only values for fixed media types",
  async (t) => {
    for (const [path, label] of [["videos", "Video"], ["live", "Live"], ["animated", "Animated"], ["audio", "Audio"]]) {
      if (path === "videos" || path === "live") {
        await menu.openPage(path);
      } else {
        await toolbar.openUrl("/library/" + path);
      }
      await toolbar.openFilters();
      await t.expect(toolbar.mediaTypeValue.innerText).eql(label);
      await t.expect(toolbar.mediaTypeInput.hasAttribute("readonly")).ok()
        .expect(toolbar.mediaTypeInput.hasAttribute("disabled")).notOk();
    }

    await menu.openPage("browse");
    for (const [query, label] of [["documents", "Document"], ["vectors", "Vector"]]) {
      await toolbar.search(query);
      await toolbar.openFilters();
      await t.expect(toolbar.mediaTypeValue.innerText).eql(label);
      await t.expect(toolbar.mediaTypeInput.hasAttribute("readonly")).ok();
    }
  }
);

test.meta("testID", "sorting-014").meta({ type: "short", mode: "public" })(
  "Common: Select a sort direction with the keyboard",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search(photoSearch);
    await toolbar.selectSort("newest", { direction: "default", search: false });
    await t.expect(page.cardTitle.nth(0).innerText).eql("Albums / 2015");

    await toolbar.openSortMenu();
    // Moves the pointer off the sort button, so the menu does not open again on hover after Enter.
    await t.hover(toolbar.sortMenu).pressKey("down tab");
    await t.expect(toolbar.sortMenu.find('button[data-sort="newest"][data-direction="reversed"]:focus').exists).ok();
    await t.pressKey("enter").expect(toolbar.sortMenu.exists).notOk();
    await toolbar.expectSort("Sort Order: Newest ↑");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015").expect(toolbar.sortMenu.exists).notOk();
  }
);

test.meta("testID", "sorting-015").meta({ type: "short", mode: "public" })(
  "Common: Sort labels by every option in both directions",
  async (t) => {
    await toolbar.openUrl("/library/labels?order=relevance");
    await t.expect(await toolbar.getSortOptions()).eql(["Relevance", "Name", "Photo Count"]);

    for (const [order, label, first] of labelSorts) {
      const forward = await labelNames(t, order, false);
      const reversed = await labelNames(t, order, true);
      await t.expect(forward[0]).eql(first).expect(reversed).notEql(forward);

      // The arrow shows the SQL direction: Relevance and Photo Count sort descending by default.
      const [defaultArrow, otherArrow] = order === "count" || order === "relevance" ? ["\u2191", "\u2193"] : ["\u2193", "\u2191"];
      await toolbar.selectSort(order, { direction: "default" });
      await toolbar.expectSort(`Sort Order: ${label} ${defaultArrow}`);
      await t.expect(labelTitle.nth(0).innerText).eql(forward[0]).expect(labelTitle.count).eql(forward.length);
      await t.expect(await visibleLabelNames()).eql(forward);

      await toolbar.selectSort(order, { direction: "reversed" });
      await toolbar.expectSort(`Sort Order: ${label} ${otherArrow}`);
      await t.expect(labelTitle.nth(0).innerText).eql(reversed[0]).expect(labelTitle.count).eql(reversed.length);
      await t.expect(await visibleLabelNames()).eql(reversed);
    }
  }
);

test.meta("testID", "sorting-016").meta({ type: "short", mode: "public" })(
  "Common: Keep the labels sort after a reload and offer it only in the sort menu",
  async (t) => {
    await toolbar.openUrl("/library/labels?order=relevance");
    const expected = (await labelNames(t, "count", true))[0];

    await toolbar.selectSort("count", { direction: "reversed" });
    await toolbar.expectSort("Sort Order: Photo Count \u2193");
    await t.expect(labelTitle.nth(0).innerText).eql(expected);

    await t.eval(() => location.reload());
    await toolbar.expectSort("Sort Order: Photo Count \u2193");
    await t.expect(labelTitle.nth(0).innerText).eql(expected);

    await menu.openPage("browse");
    await menu.openPage("labels");
    await toolbar.expectSort("Sort Order: Photo Count \u2193");
    await t.expect(labelTitle.nth(0).innerText).eql(expected);

    // Waits for the open menu and its permanent entry, so the missing entries are checked in the open menu.
    await t.hover(toolbar.menuButton).expect(Selector(".action-docs").visible).ok();
    for (const action of ["sort-by-relevance", "sort-by-name", "sort-by-count"]) {
      await toolbar.checkToolbarActionAvailability(action, false);
    }

    await toolbar.selectSort("relevance", { direction: "default" });
    await toolbar.expectSort("Sort Order: Relevance \u2191");
  }
);

test.meta("testID", "sorting-017").meta({ type: "short", mode: "public" })(
  "Common: Send the sort direction as an order suffix",
  async (t) => {
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search(photoSearch);
    await toolbar.selectSort("size", { direction: "reversed" });
    await t.expect(locationSearch()).contains("order=size-asc").expect(locationSearch()).notContains("reverse");
    await toolbar.selectSort("title", { direction: "default" });
    await t.expect(locationSearch()).match(/order=title(&|$)/);
    await toolbar.selectSort("title", { direction: "reversed" });
    await t.expect(locationSearch()).contains("order=title-desc");
    await toolbar.selectSort("newest", { direction: "default" });
    await t.expect(locationSearch()).match(/order=newest(&|$)/);

    await toolbar.openUrl("/library/labels?order=relevance");
    await toolbar.selectSort("count", { direction: "reversed" });
    await t.expect(locationSearch()).contains("order=count-asc").expect(locationSearch()).notContains("reverse");
    await t.expect(await labelNames(t, "count-asc", false)).eql(await labelNames(t, "count", true));
  }
);

test.meta("testID", "sorting-018").meta({ type: "short", mode: "public" })(
  "Common: Choose the order and direction of an album in the Edit Album dialog",
  async (t) => {
    const christmas = await albumByTitle(t, "Christmas");
    await t.expect(christmas).ok();
    t.ctx.restoreOrder = christmas.Order;
    await setAlbumOrder(t, christmas.UID, "title");

    await menu.openPage("albums");
    await album.openAlbumWithUid(christmas.UID);
    const forward = [];
    const count = await page.cardTitle.count;
    await t.expect(count).gt(1);
    for (let index = 0; index < count; index++) {
      forward.push(await page.cardTitle.nth(index).innerText);
    }

    await toolbar.triggerToolbarAction("edit");
    await t.expect(albumDialog.sortOrderValue.value).contains("Title");
    await t.expect(albumDialog.sortOrderDirection.getAttribute("data-direction")).eql("default");
    await t.expect(albumDialog.sortOrderDirection.getAttribute("aria-label")).eql("Sort Order: Title \u2191");
    await t.click(albumDialog.sortOrderDirection);
    await t.expect(albumDialog.sortOrderDirection.getAttribute("data-direction")).eql("reversed");
    // The menu rows show the current order with its arrow.
    await t.click(albumDialog.sortOrderSelect);
    await t.expect(Selector('.p-sort-select__menu button[data-sort="title"][data-direction="reversed"]').getAttribute("aria-pressed")).eql("true");
    await t.pressKey("esc").expect(Selector(".p-sort-select__menu").visible).notOk();
    await t.click(albumDialog.dialogSave);

    await t.expect((await albumByTitle(t, "Christmas")).Order).eql("title-desc");
    await t.eval(() => location.reload());
    await t.expect(page.cardTitle.nth(0).innerText).eql(forward[forward.length - 1]);
    await t.expect(page.cardTitle.nth(count - 1).innerText).eql(forward[0]);

    await toolbar.triggerToolbarAction("edit");
    await page.chooseSortSelect(albumDialog.sortOrderSelect, "newest");
    await t.expect(albumDialog.sortOrderDirection.getAttribute("data-direction")).eql("default");
    await t.click(albumDialog.dialogSave);
    await t.expect((await albumByTitle(t, "Christmas")).Order).eql("newest");

    // Chooses order and direction in one click with the arrow of the menu row.
    await toolbar.triggerToolbarAction("edit");
    await page.chooseSortSelect(albumDialog.sortOrderSelect, "name", "reversed");
    await t.expect(albumDialog.sortOrderDirection.getAttribute("data-direction")).eql("reversed");
    await t.click(albumDialog.dialogSave);
    await t.expect((await albumByTitle(t, "Christmas")).Order).eql("name-desc");
  }
).after(async (t) => {
  if (t.ctx.restoreOrder !== undefined) {
    const christmas = await albumByTitle(t, "Christmas");
    await setAlbumOrder(t, christmas.UID, t.ctx.restoreOrder);
  }
});

test.meta("testID", "sorting-019").meta({ type: "short", mode: "public" })("Common: Sort by title and date within an album", async (t) => {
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

test.meta("testID", "sorting-020").meta({ type: "short", mode: "public" })(
  "Common: Sort an album by its stored order and by URL orders with and without a suffix",
  async (t) => {
    const cat = "Albums / 2015";
    const tower = "Tower / Cilaos / 2015";
    const titles = page.cardTitle.filterVisible();

    // Holiday stores "newest-desc" or its alias "oldest"; both show Newest with the up arrow.
    const storedOrder = (await albumByTitle(t, "Holiday")).Order;
    await album.openCollection("albums", "Holiday");
    await toolbar.expectSort("Sort Order: Newest \u2191");
    await t.expect(titles.nth(0).innerText).eql(tower).expect(titles.nth(1).innerText).eql(cat);

    // The legacy reverse flag applies to an order without a suffix; the alias storage flips the stored direction.
    const reverseLabel = storedOrder === "oldest" ? "Newest \u2193" : "Newest \u2191";
    const reverseFirst = storedOrder === "oldest" ? cat : tower;

    const path = await album.albumPath();
    for (const [query, label, first] of [
      ["order=title", "Title \u2193", cat],
      ["order=title-asc", "Title \u2193", cat],
      ["order=title-desc", "Title \u2191", tower],
      ["order=title&reverse=true", "Title \u2191", tower],
      ["order=newest", "Newest \u2193", cat],
      ["reverse=true", reverseLabel, reverseFirst],
      ["order=newest-desc", "Newest \u2191", tower],
      ["order=oldest", "Newest \u2191", tower],
      ["order=newest&reverse=true", "Newest \u2191", tower],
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
