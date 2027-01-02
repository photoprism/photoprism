import { Selector } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Menu from "../page-model/menu";
import Album from "../page-model/album";
import Toolbar from "../page-model/toolbar";
import ContextMenu from "../page-model/context-menu";
import Photo from "../page-model/photo";
import Page from "../page-model/page";
import PhotoViewer from "../page-model/photoviewer";
import Notifies from "../page-model/notifications";
import AlbumDialog from "../page-model/dialog-album";
import { helperBeforeFixture, helperBeforeEach, helperAfterEach } from "../page-model/helpers";

fixture`Test folders`.page`${testcafeconfig.url}`
  .beforeEach(async t => {
    await helperBeforeEach(t);
  })
  .afterEach(async t => {
    await helperAfterEach(t);
  })
  .before(async ctx => {
    await helperBeforeFixture(ctx);
  });

const menu = new Menu();
const album = new Album();
const toolbar = new Toolbar();
const contextmenu = new ContextMenu();
const photo = new Photo();
const page = new Page();
const photoviewer = new PhotoViewer();
const notifies = new Notifies();
const albumdialog = new AlbumDialog();

test.meta("testID", "folders-001").meta({ type: "short", mode: "public" })("Common: View folders", async (t) => {
  await menu.openPage("folders");

  await t
    .expect(Selector("button").withText("BotanicalGarden").visible)
    .ok()
    .expect(Selector("button").withText("Kanada").visible)
    .ok()
    .expect(Selector("button").withText("KorsikaAdventure").visible)
    .ok();
});

test.meta("testID", "folders-002").meta({ mode: "public" })("Common: Update folder details", async (t) => {
  await menu.openPage("folders");
  await toolbar.search("Kanada");
  const AlbumUid = await album.getNthAlbumUid("all", 0);
  await t.expect(page.cardTitle.nth(0).innerText).contains("Kanada");

  await t.click(page.cardTitle.nth(0));

  await t
    .expect(albumdialog.title.value)
    .eql("Kanada")
    .expect(albumdialog.location.value)
    .eql("")
    .expect(albumdialog.description.value)
    .eql("")
    .expect(albumdialog.category.value)
    .eql("");

  await t
    .typeText(albumdialog.title, "MyFolder", { replace: true })
    .typeText(albumdialog.location, "United States", { replace: true })
    .typeText(albumdialog.description, "Last holiday")
    .typeText(albumdialog.category, "Mountains")
    .pressKey("enter")
    .click(albumdialog.dialogSave);

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("MyFolder")
    .expect(page.cardDescription.nth(0).innerText)
    .contains("Last holiday")
    .expect(Selector("button.meta-category").innerText)
    .contains("Mountains")
    .expect(Selector("button.meta-location").innerText)
    .contains("United States");

  await album.openNthAlbum(0);

  await t
    .expect(album.headerDescription.innerText)
    .contains("Last holiday")
    .expect(album.headerTitle.innerText)
    .contains("MyFolder");

  await menu.openPage("folders");
  if (t.browser.platform === "mobile") {
    await toolbar.search("category:Mountains");
  } else {
    await toolbar.setFilter("category", "Mountains");
  }

  await t.expect(page.cardTitle.nth(0).innerText).contains("MyFolder");

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");

  await t
    .expect(albumdialog.description.value)
    .eql("Last holiday")
    .expect(albumdialog.category.value)
    .eql("Mountains")
    .expect(albumdialog.location.value)
    .eql("United States");

  await t
    .typeText(albumdialog.title, "Kanada", { replace: true })
    .click(albumdialog.category)
    .click(albumdialog.category)
    .pressKey("ctrl+a delete")
    .click(albumdialog.description)
    .pressKey("ctrl+a delete")
    .pressKey("enter")
    .click(albumdialog.location)
    .pressKey("ctrl+a delete")
    .pressKey("enter")
    .click(albumdialog.dialogSave);
  await menu.openPage("folders");
  await toolbar.search("Kanada");

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("Kanada")
    .expect(page.cardDescription.exists)
    .notOk();

  // Card-level checks aren't sufficient for these fields: the location button can render
  // via the album's Country/State fallback, and the category never had a card affordance.
  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");
  await t.expect(albumdialog.location.value).eql("").expect(albumdialog.category.value).eql("");
  await t.click(albumdialog.dialogCancel);
});

test.meta("testID", "folders-003").meta({ mode: "public" })("Common: Create, Edit, delete sharing link", async () => {
  await page.testCreateEditDeleteSharingLink("folders");
});

test.meta("testID", "folders-004").meta({ mode: "public" })(
  "Common: Create/delete album-clone from folder",
  async (t) => {
    await menu.openPage("albums");
    const AlbumCount = await album.getAlbumCount("all");
    await toolbar.search("Holiday");
    const HolidayAlbumUid = await album.getNthAlbumUid("all", 0);
    await album.openAlbumWithUid(HolidayAlbumUid);
    const InitialPhotoCountHoliday = await photo.getPhotoCount("all");
    await menu.openPage("folders");
    await toolbar.search("Kanada");
    const KanadaFolderUid = await album.getAlbumUidByTitle("Kanada");
    await album.openAlbumWithUid(KanadaFolderUid);
    const PhotoCountInFolder = await photo.getPhotoCount("all");
    const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
    await menu.openPage("folders");
    await album.selectAlbumFromUID(KanadaFolderUid);
    await contextmenu.triggerContextMenuAction("clone", ["Holiday", "NotYetExistingAlbumForFolder"]);
    await menu.openPage("albums");
    const AlbumCountAfterCreation = await album.getAlbumCount("all");

    await t.expect(AlbumCountAfterCreation).eql(AlbumCount + 1);

    await toolbar.search("NotYetExistingAlbumForFolder");
    const AlbumUid = await album.getNthAlbumUid("all", 0);
    await album.openAlbumWithUid(AlbumUid);
    const PhotoCountInAlbum = await photo.getPhotoCount("all");

    await t.expect(PhotoCountInAlbum).eql(PhotoCountInFolder);

    await photo.checkPhotoVisibility(FirstPhotoUid, true);
    await menu.openPage("albums");
    await album.selectAlbumFromUID(AlbumUid);
    await contextmenu.triggerContextMenuAction("delete", "");
    const AlbumCountAfterDelete = await album.getAlbumCount("all");

    await t.expect(AlbumCountAfterDelete).eql(AlbumCount);

    await album.openAlbumWithUid(HolidayAlbumUid);
    await photo.selectPhotoFromUID(FirstPhotoUid);
    await contextmenu.triggerContextMenuAction("remove", "");
    const PhotoCountHolidayAfterDelete = await photo.getPhotoCount("all");

    await t.expect(PhotoCountHolidayAfterDelete).eql(InitialPhotoCountHoliday);

    await menu.openPage("folders");
    await album.openAlbumWithUid(KanadaFolderUid);
    await photo.checkPhotoVisibility(FirstPhotoUid, true);
  }
);

test.meta("testID", "folders-005").meta({ type: "short", mode: "public" })(
  "Common: Verify folder sort options",
  async (t) => {
    await menu.openPage("folders");
    const options = await toolbar.getSortOptions();
    await t.expect(options).eql(["Name", "Favorites", "Newest", "Location", "Recently Added"]);
  }
);

test.meta("testID", "folders-006").meta({ type: "short", mode: "public" })(
  "Common: Set album cover from Folders Page",
  async (t) => {
    await menu.openPage("folders");
    await toolbar.search("Greece");
    const GreeceFolderUid = await album.getAlbumUidByTitle("Greece");
    const InitialCover = await album.getAlbumCoverStyle(GreeceFolderUid);
    await album.openAlbumWithUid(GreeceFolderUid);
    const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
    const SecondPhotoPreview = await photo.getPhotoPreviewStyle(SecondPhotoUid);

    await t.expect(SecondPhotoPreview).notEql(InitialCover);

    await photoviewer.openPhotoViewer("uid", SecondPhotoUid);
    await photoviewer.triggerPhotoViewerAction("cover");
    await notifies.waitForSpecficEvent("Changes successfully saved");
    await photoviewer.triggerPhotoViewerAction("close-button");
    await menu.openPage("folders");
    await toolbar.search("Greece");
    const NewCover = await album.getAlbumCoverStyle(GreeceFolderUid);

    await t.expect(NewCover).eql(SecondPhotoPreview);
  }
);

test.meta("testID", "folders-007").meta({ type: "short", mode: "public" })("Common: Keep Images folder search scoped across reload and clear", async (t) => {
  const tower = "pqmxlr12pi8arvey";
  const outsidePhoto = "pqnah1f2zizijo2k";

  await menu.openPage("browse");
  await toolbar.search("title:Visitor*");
  await photo.checkPhotoVisibility(outsidePhoto, true);

  await album.openCollection("folders", "Images");
  await toolbar.searchAlbum("name:panorama_video_360");
  const otherPhoto = await photo.getNthPhotoUid("all", 0);
  await photo.checkPhotoVisibility(otherPhoto, true);
  await toolbar.searchAlbum("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);
  await photo.checkPhotoVisibility(otherPhoto, false);

  await t.eval(() => window.location.reload());
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(toolbar.albumSearchInput.value).eql("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);
  await photo.checkPhotoVisibility(otherPhoto, false);

  await toolbar.searchAlbum("title:Visitor*");
  await t.expect(album.emptyResults.visible).ok();
  await photo.checkPhotoVisibility(outsidePhoto, false);
  await t.expect(album.clearSearchAction.textContent).match(/^\s*Clear\s*$/);
  await t.click(album.clearSearchAction);
  await notifies.waitForPhotosToLoad(8000);
  await photo.checkPhotoVisibility(otherPhoto, true);
});

test.meta("testID", "folders-008").meta({ type: "short", mode: "public" })("Common: Keep the compact Images folder toolbar usable", async (t) => {
  await album.openCollection("folders", "Images");
  await t.expect(toolbar.albumCoverToolbar.visible).ok();
  await t.scrollBy(0, 700);
  await t.expect(toolbar.albumCoverToolbar.exists).notOk();
  await t.expect(toolbar.albumBackAction.visible).ok().expect(toolbar.compactAlbumTitle.withText("Images").visible).ok();
  await t.expect(toolbar.albumSearchAction.visible).ok();
  await t.expect(toolbar.albumSortAction.visible).ok();
  await t.expect(toolbar.viewMenuAction.visible).ok();
  await t.expect(toolbar.menuButton.visible).ok();
});
