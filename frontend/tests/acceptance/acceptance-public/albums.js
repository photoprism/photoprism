import { Selector } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Menu from "../page-model/menu";
import Album from "../page-model/album";
import Toolbar from "../page-model/toolbar";
import ContextMenu from "../page-model/context-menu";
import Photo from "../page-model/photo";
import PhotoViewer from "../page-model/photoviewer";
import Page from "../page-model/page";
import AlbumDialog from "../page-model/dialog-album";
import PhotoEdit from "../page-model/photo-edit";
import Notifies from "../page-model/notifications";
import { createCoverFixture, helperBeforeFixture, helperBeforeEach, helperAfterEach, logTime, logTimeEnd } from "../page-model/helpers";

fixture`Test albums`
  .page`${testcafeconfig.url}`
  .beforeEach(async t => {
    await helperBeforeEach(t);
    t.ctx.viewport = await t.eval(() => ({ width: window.innerWidth, height: window.innerHeight }));
  })
  .afterEach(async t => {
    try {
      if (t.ctx.viewport) {
        const { width, height } = t.ctx.viewport;
        if (await t.eval(() => window.innerWidth !== width || window.innerHeight !== height, { dependencies: { width, height } })) {
          await t.resizeWindow(width, height);
        }
      }
    } finally {
      await helperAfterEach(t);
    }
  })
  .before(async ctx => {
    await helperBeforeFixture(ctx);
  });

const menu = new Menu();
const album = new Album();
const toolbar = new Toolbar();
const contextmenu = new ContextMenu();
const photo = new Photo();
const photoviewer = new PhotoViewer();
const page = new Page();
const albumdialog = new AlbumDialog();
const photoedit = new PhotoEdit();
const notifies = new Notifies();

test.meta("testID", "albums-001").meta({ type: "short", mode: "public" })("Common: Create/delete album on /albums", async (t) => {
  await menu.openPage("albums");
  const AlbumCount = await album.getAlbumCount("all");
  await toolbar.triggerToolbarAction("add");
  const AlbumCountAfterCreate = await album.getAlbumCount("all");
  const NewAlbumUid = await album.getNthAlbumUid("all", 0);

  await t.expect(AlbumCountAfterCreate).eql(AlbumCount + 1);

  await album.selectAlbumFromUID(NewAlbumUid);
  await contextmenu.triggerContextMenuAction("delete", "");
  const AlbumCountAfterDelete = await album.getAlbumCount("all");

  await t.expect(AlbumCountAfterDelete).eql(AlbumCountAfterCreate - 1);
});

test.meta("testID", "albums-002").meta({ type: "short", mode: "public" })("Common: Create/delete album during add to album", async (t) => {
  await menu.openPage("albums");
  const AlbumCount = await album.getAlbumCount("all");
  await menu.openPage("browse");
  await toolbar.search("photo:true");
  const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
  const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);

  await page.clickCardTitleOfUID(FirstPhotoUid);

  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Favorite").visible) // make sure the UI is there
    .ok()
    .expect(Selector("td").withText("Albums").exists)
    .notOk()
    .expect(Selector("td").withText("NotYetExistingAlbum").exists)
    .notOk()
    .click(photoedit.dialogClose);

  await photo.selectPhotoFromUID(SecondPhotoUid);
  await photo.selectPhotoFromUID(FirstPhotoUid);
  await contextmenu.triggerContextMenuAction("album", "NotYetExistingAlbum");

  await page.clickCardTitleOfUID(FirstPhotoUid);

  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Albums").visible)
    .ok()
    .expect(Selector("td").withText("NotYetExistingAlbum").visible)
    .ok()
    .click(photoedit.dialogClose);

  await menu.openPage("albums");
  const AlbumCountAfterCreation = await album.getAlbumCount("all");

  await t.expect(AlbumCountAfterCreation).eql(AlbumCount + 1);

  await toolbar.search("NotYetExistingAlbum");
  const AlbumUid = await album.getNthAlbumUid("all", 0);
  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("delete");
  await t.navigateTo("/library/albums");
  await notifies.waitForAlbumsToLoad(7000);
  const AlbumCountAfterDelete = await album.getAlbumCount("all");

  await t.expect(AlbumCountAfterDelete).eql(AlbumCount);

  await menu.openPage("browse");
  await toolbar.search("photo:true");
  await page.clickCardTitleOfUID(FirstPhotoUid);

  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Favorite").visible) // make sure the UI is there
    .ok()
    .expect(Selector("td").withText("Albums").exists)
    .notOk()
    .expect(Selector("td").withText("NotYetExistingAlbum").exists)
    .notOk()
    .click(photoedit.dialogClose);
});

test.meta("testID", "albums-003").meta({ type: "short", mode: "public" })("Common: Update album details", async (t) => {
  await menu.openPage("albums");
  await toolbar.search("Holiday");
  const AlbumUid = await album.getNthAlbumUid("all", 0);

  await t.expect(page.cardTitle.nth(0).innerText).contains("Holiday");

  await t.click(page.cardTitle.nth(0)).typeText(albumdialog.title, "Animals", { replace: true });

  await t.expect(albumdialog.description.value).eql("").expect(albumdialog.category.value).eql("");

  await t.typeText(albumdialog.description, "All my animals").typeText(albumdialog.category, "Pets").pressKey("enter").click(albumdialog.dialogSave);

  await t.expect(page.cardTitle.nth(0).innerText).contains("Animals");

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");
  await t.typeText(albumdialog.title, "Holiday", { replace: true });

  await t.expect(albumdialog.description.value).eql("All my animals").expect(albumdialog.category.value).eql("Pets");

  await t.click(albumdialog.description).pressKey("ctrl+a delete");
  await t.click(albumdialog.category).click(albumdialog.category).pressKey("ctrl+a delete").click(Selector("form.form-album-edit div.v-toolbar-title"));
  await t.expect(albumdialog.category.value).eql("");
  await t.click(albumdialog.dialogSave);
  await menu.openPage("albums");

  await t.expect(Selector("div").withText("Holiday").visible).ok().expect(Selector("div").withText("Animals").exists).notOk();

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");
  await t.expect(albumdialog.category.value).eql("");
  await t.click(albumdialog.dialogCancel);
});

test.meta("testID", "albums-004").meta({ type: "short", mode: "public" })("Common: Add/Remove Photos to/from multiple albums", async (t) => {
  // Get initial counts for both Holiday and Christmas albums
  await menu.openPage("albums");
  await notifies.waitForPhotosToLoad(2000);
  await toolbar.search("Holiday");
  const HolidayAlbumUid = await album.getNthAlbumUid("all", 0);
  await album.openAlbumWithUid(HolidayAlbumUid);
  const HolidayPhotoCount = await photo.getPhotoCount("all");
  await menu.openPage("albums");
  await toolbar.search("Christmas");
  const ChristmasAlbumUid = await album.getNthAlbumUid("all", 0);
  await album.openAlbumWithUid(ChristmasAlbumUid);
  const ChristmasPhotoCount = await photo.getPhotoCount("all");

  // Select photos to add to albums
  await menu.openPage("browse");
  await toolbar.search("photo:true");
  const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
  const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);

  // Verify photos are not in any albums initially
  await page.clickCardTitleOfUID(FirstPhotoUid);
  logTime("infoTab");
  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Favorite").visible) // make sure the UI is there
    .ok()
    .expect(Selector("td").withText("Albums").exists) // visible.notOk takes 5 seconds 
    .notOk()
    .expect(Selector("td").withText("Holiday").exists) // visible.notOk takes 5 seconds
    .notOk()
    .expect(Selector("td").withText("Christmas").exists) // visible.notOk takes 5 seconds
    .notOk()
    .click(photoedit.dialogClose);

  logTimeEnd("infoTab");
  // Select both photos and add to multiple albums simultaneously
  await photo.selectPhotoFromUID(SecondPhotoUid);
  await photoviewer.openPhotoViewer("uid", FirstPhotoUid);
  await photoviewer.triggerPhotoViewerAction("select-toggle");
  await photoviewer.triggerPhotoViewerAction("close-button");
  await contextmenu.triggerContextMenuAction("album", ["Holiday", "Christmas", "Food"]);

  // Verify photos were added to Holiday album
  await menu.openPage("albums");
  await album.openAlbumWithUid(HolidayAlbumUid);
  const HolidayPhotoCountAfterAdd = await photo.getPhotoCount("all");
  await t.expect(HolidayPhotoCountAfterAdd).eql(HolidayPhotoCount + 2);

  // Verify photos were added to Christmas album
  await menu.openPage("albums");
  await album.openAlbumWithUid(ChristmasAlbumUid);
  const ChristmasPhotoCountAfterAdd = await photo.getPhotoCount("all");
  await t.expect(ChristmasPhotoCountAfterAdd).eql(ChristmasPhotoCount + 2);

  // Verify photo info shows all albums
  await menu.openPage("browse");
  await toolbar.search("photo:true");
  await page.clickCardTitleOfUID(FirstPhotoUid);
  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Albums").visible)
    .ok()
    .expect(Selector("td").withText("Holiday").visible)
    .ok()
    .expect(Selector("td").withText("Food").visible)
    .ok()
    .expect(Selector("td").withText("Christmas").visible)
    .ok()
    .click(photoedit.dialogClose);

  // Remove photos from Holiday album and verify count
  await menu.openPage("albums");
  await album.openAlbumWithUid(HolidayAlbumUid);
  await photo.selectPhotoFromUID(FirstPhotoUid);
  await photo.selectPhotoFromUID(SecondPhotoUid);
  await contextmenu.triggerContextMenuAction("remove", "");
  const HolidayPhotoCountAfterRemove = await photo.getPhotoCount("all");
  await t.expect(HolidayPhotoCountAfterRemove).eql(HolidayPhotoCountAfterAdd - 2);

  // Verify photos are still in Christmas album
  await menu.openPage("albums");
  await album.openAlbumWithUid(ChristmasAlbumUid);
  const ChristmasPhotoCountAfterHolidayRemove = await photo.getPhotoCount("all");
  await t.expect(ChristmasPhotoCountAfterHolidayRemove).eql(ChristmasPhotoCountAfterAdd);

  // Verify photo info shows only Christmas album now
  await menu.openPage("browse");
  await toolbar.search("photo:true");
  await page.clickCardTitleOfUID(FirstPhotoUid);
  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Albums").visible)  // We now know the UI is there
    .ok()
    .expect(Selector("td").withText("Holiday").exists)  // visible.notOk takes 5 seconds
    .notOk()
    .expect(Selector("td").withText("Christmas").visible)
    .ok()
    .click(photoedit.dialogClose);

  // Remove photos from Christmas album to clean up
  await menu.openPage("albums");
  await album.openAlbumWithUid(ChristmasAlbumUid);
  await photo.selectPhotoFromUID(FirstPhotoUid);
  await photo.selectPhotoFromUID(SecondPhotoUid);
  await contextmenu.triggerContextMenuAction("remove", "");
  const ChristmasPhotoCountAfterRemove = await photo.getPhotoCount("all");
  await t.expect(ChristmasPhotoCountAfterRemove).eql(ChristmasPhotoCount);

  // Delete Food album
  await menu.openPage("albums");
  await toolbar.search("Food");
  const FoodUid = await album.getNthAlbumUid("all", 0);
  await album.selectAlbumFromUID(FoodUid);
  await contextmenu.triggerContextMenuAction("delete", "");

  // Final verification that photos are not in any albums
  await menu.openPage("browse");
  await toolbar.search("photo:true");
  await page.clickCardTitleOfUID(FirstPhotoUid);
  await t
    .click(photoedit.infoTab)
    .expect(Selector("td").withText("Favorite").visible) // make sure the UI is there
    .ok()
    .expect(Selector("td").withText("Albums").exists)// visible.notOk takes 5 seconds
    .notOk()
    .expect(Selector("td").withText("Food").exists) // visible.notOk takes 5 seconds
    .notOk()
    .expect(Selector("td").withText("Holiday").exists) // visible.notOk takes 5 seconds
    .notOk()
    .expect(Selector("td").withText("Christmas").exists) // visible.notOk takes 5 seconds
    .notOk()
    .click(photoedit.dialogClose);
});

test.meta("testID", "albums-004-duplicate").meta({ type: "short", mode: "public" })(
  "Common: Album duplication when selecting from dropdown then typing same name",
  async (t) => {
    await menu.openPage("browse");
    await toolbar.search("photo:true");
    const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
    await photo.selectPhotoFromUID(FirstPhotoUid);

    await contextmenu.openContextMenu();
    await t.click(Selector("button.action-album"));

    await t.click(Selector(".input-albums input:not([type='hidden'])"));
    const holidayOption = Selector("div").withText("Holiday").parent('div[role="option"]');

    if (await holidayOption.visible) {
      await t.click(holidayOption);
      const afterDropdown = await Selector("span.v-chip").withText("Holiday").count;
      await t.expect(afterDropdown).eql(1, "Should have 1 chip after dropdown selection");

      await t.click(Selector(".input-albums input:not([type='hidden'])"));
      await t.typeText(Selector(".input-albums input:not([type='hidden'])"), "Holiday", { replace: true }).pressKey("enter");

      const afterTyping = await Selector("span.v-chip").withText("Holiday").count;
      await t.expect(afterTyping).eql(1, "Should still have only 1 chip after typing duplicate");
    }

    await t.click(Selector(".action-cancel"));
  }
);

test.meta("testID", "albums-005").meta({ mode: "public" })("Common: Use album search and filters", async (t) => {
  await menu.openPage("albums");
  if (t.browser.platform === "mobile") {
    await toolbar.search("category:Family");
  } else {
    await toolbar.setFilter("category", "Family");
  }

  await t.expect(page.cardTitle.nth(0).innerText).contains("Christmas");
  const AlbumCount = await album.getAlbumCount("all");
  await t.expect(AlbumCount).eql(1);

  if (t.browser.platform !== "mobile") {
    await toolbar.setFilter("category", "All Categories");
  }

  await toolbar.search("Holiday");

  await t.expect(page.cardTitle.nth(0).innerText).contains("Holiday");
  const AlbumCount2 = await album.getAlbumCount("all");
  await t.expect(AlbumCount2).eql(1);
});

test.meta("testID", "albums-006").meta({ mode: "public" })("Common: Test album autocomplete", async (t) => {
  await menu.openPage("browse");
  await toolbar.search("photo:true");
  const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
  await photo.selectPhotoFromUID(FirstPhotoUid);
  await contextmenu.openContextMenu();
  await t.click(Selector("button.action-album")).click(Selector(".input-albums input:not([type='hidden'])"));

  await t.expect(page.selectOption.withText("Holiday").visible).ok().expect(page.selectOption.withText("Christmas").visible).ok();

  await t.typeText(Selector(".input-albums input:not([type='hidden'])"), "C", { replace: true });

  await t
    .expect(page.selectOption.withText("Holiday").visible)
    .notOk()
    .expect(page.selectOption.withText("Christmas").visible)
    .ok()
    .expect(page.selectOption.withText("C").visible)
    .ok();
});

test.meta("testID", "albums-007").meta({ type: "short", mode: "public" })("Common: Create, Edit, delete sharing link", async () => {
  await page.testCreateEditDeleteSharingLink("albums");
});

test.meta("testID", "albums-008").meta({ type: "short", mode: "public" })("Common: Verify album sort options", async (t) => {
  await menu.openPage("albums");
  const options = await toolbar.getSortOptions();
  await t.expect(options).eql(["Name", "Favorites", "Location", "Recently Added", "Recently Edited"]);
});

test.meta("testID", "albums-009").meta({ type: "short", mode: "public" })("Common: Set album cover from Albums Page", async (t) => {
  await menu.openPage("albums");
  await toolbar.search("Holiday");
  const HolidayAlbumUid = await album.getAlbumUidByTitle("Holiday");
  const InitialCover = await album.getAlbumCoverStyle(HolidayAlbumUid);
  await album.openAlbumWithUid(HolidayAlbumUid);
  const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
  const FirstPhotoPreview = await photo.getPhotoPreviewStyle(FirstPhotoUid);

  await t.expect(FirstPhotoPreview).notEql(InitialCover);

  await photoviewer.openPhotoViewer("uid", FirstPhotoUid);
  await photoviewer.triggerPhotoViewerAction("cover");
  await notifies.waitForSpecficEvent("Changes successfully saved");
  await photoviewer.triggerPhotoViewerAction("close-button");
  await menu.openPage("albums");
  await toolbar.search("Holiday");
  const NewCover = await album.getAlbumCoverStyle(HolidayAlbumUid);

  await t.expect(NewCover).eql(FirstPhotoPreview);
});

test.meta("testID", "albums-010").meta({ type: "short", mode: "public" })("Common: Limit title searches to the Holiday album", async (t) => {
  const tower = "pqmxlr12pi8arvey";
  const viewpoint = "pqmxlr7188hz4bih";

  await album.openCollection("albums", "Christmas");
  await photo.checkPhotoVisibility(viewpoint, true);

  await album.openCollection("albums", "Holiday");
  await toolbar.searchAlbum("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);

  await toolbar.searchAlbum("title:Viewpoint*");
  await t.expect(album.emptyResults.visible).ok().expect(photo.results.count).eql(0);
  await t.click(album.clearSearchAction);
  await t.expect(photo.results.count).eql(2);
  await photo.checkPhotoVisibility(tower, true);
});

const headerPhotoUids = ["pqmxlr23mv73aj2f", "pqmxlr12pi8arvey"];
const initialHeaderCover = "034df4b8198eed40096e35d11a6eb8ac6f7f9773";

test.meta("testID", "albums-011").meta({ type: "short", mode: "public" })("Common: Clip and expand a long album description", async (t) => {
  const shortDescription = "A holiday by the sea.";

  await album.openCollection("albums", "Holiday");
  await toolbar.triggerToolbarAction("edit");
  await t.typeText(albumdialog.description, shortDescription, { replace: true });
  await t.click(albumdialog.dialogSave);
  await t.expect(album.headerDescription.innerText).eql(shortDescription);
  await t.expect(album.headerMoreAction.exists).notOk();

  await toolbar.triggerToolbarAction("edit");
  await t.typeText(albumdialog.description, "A long album description for the expanded header. ".repeat(45), { replace: true, paste: true });
  await t.click(albumdialog.dialogSave);
  await t.expect(album.headerMoreAction.getAttribute("aria-expanded")).eql("false");
  await t.click(album.headerMoreAction).expect(album.headerMoreAction.getAttribute("aria-expanded")).eql("true");
  await t.click(album.headerMoreAction).expect(album.headerMoreAction.getAttribute("aria-expanded")).eql("false");
});

test.meta("testID", "albums-012").meta({ type: "short", mode: "public" })("Common: Show the new cover after changing it in the photo viewer", async (t) => {
  const nextCover = "d6b4bae772d416d26ad2f13caa35ea06ac58792a";
  const uid = await createCoverFixture(t, `Album Cover ${Date.now()}`, headerPhotoUids, initialHeaderCover);

  await menu.openPage("albums");
  await album.openAlbumWithUid(uid);
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/t/${initialHeaderCover}/`);
  await t.expect(album.headerCover.loaded).ok();

  await photoviewer.openPhotoViewer("uid", headerPhotoUids[1]);
  await photoviewer.triggerPhotoViewerAction("cover");
  await notifies.waitForSpecficEvent("Changes successfully saved", 8000);
  await photoviewer.triggerPhotoViewerAction("close-button");
  await t.expect(album.headerCover.getAttribute("src")).contains(`/t/${nextCover}/`);
  await t.expect(album.headerCover.loaded).ok();
});

test.meta("testID", "albums-013").meta({ type: "short", mode: "public" })("Common: Apply the sampled scrims to a bright cover throughout collapse", async (t) => {
  await t.resizeWindow(900, 550);
  await album.openMockCover("#f5f5f5", "d7d8e9b9e5758bd56e95b212714dea53a1ffd9af", page.cardTitle); // Beach / Greece
  // The fixture album has no description, so its title only needs the contrast for large text.
  await t.expect(album.coverStyleNumber(".p-album-header", "--album-cover-shade")).eql(0.4);
  await t.expect(album.coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0.52);
  await t.expect(album.scrimDeficit(".album-header-copy", "--album-cover-shade")).lte(0, "Caption must apply its full sampled shade");
  await t.expect(album.scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar must apply its full sampled shade");

  await album.scrollToCoverMidpoint();
  await t.expect(album.scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar shade must persist during collapse");
  await album.expectToolbarBlend();
});

test.meta("testID", "albums-014").meta({ type: "short", mode: "public" })("Common: Apply the default toolbar scrim when a dark cover collapses", async (t) => {
  await t.resizeWindow(900, 550);
  await album.openMockCover("#222", "95d6c620e4c91361d3df4f0bb43f7b1113e419ca", page.cardTitle); // Zebra / South Africa
  await t.expect(album.coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0);

  await album.scrollToCoverMidpoint();
  await t.expect(album.coverStyleNumber(".album-toolbar--cover", "--album-toolbar-shade")).eql(0.54);
  await t.expect(album.scrimDeficit(".album-toolbar--cover", "--album-toolbar-shade")).lte(0, "Toolbar must apply the default scrim during collapse");
  await album.expectToolbarBlend();
});

test.meta("testID", "albums-015").meta({ type: "short", mode: "public" })("Common: Show a wide cover for an album without pictures", async (t) => {
  const created = await t.request({ url: `${testcafeconfig.api}albums`, method: "post", body: { Title: `Album Without Pictures ${Date.now()}` } });
  await t.expect(created.status).eql(201);

  // The translucent placeholder is sampled over the dark theme background, so it needs less than the default shade.
  await toolbar.openUrl(`/library/albums/${created.body.UID}/view`);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/albums/${created.body.UID}/t/`).expect(album.headerCover.loaded).ok();
  await t.expect(album.coverRatio()).within(2.9, 3.1);
  await t.expect(album.coverStyleNumber(".p-album-header", "--album-cover-shade")).lt(0.54);
});
