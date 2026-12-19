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

fixture`Test states`
  .page`${testcafeconfig.url}`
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

test.meta("testID", "states-001").meta({ mode: "public" })("Common: Update state details", async (t) => {
  await menu.openPage("states");
  await toolbar.search("Canada");
  const AlbumUid = await album.getNthAlbumUid("all", 0);

  await t.expect(page.cardTitle.nth(0).innerText).contains("British Columbia");

  await t.click(page.cardTitle.nth(0));

  await t
    .expect(albumdialog.title.value)
    .eql("British Columbia")
    .expect(albumdialog.location.value)
    .eql("Canada")
    .expect(albumdialog.description.value)
    .eql("")
    .expect(albumdialog.category.value)
    .eql("");

  await t
    .typeText(albumdialog.title, "Wonderland", { replace: true })
    .typeText(albumdialog.location, "Earth", { replace: true })
    .typeText(albumdialog.description, "We love earth", { replace: true })
    .typeText(albumdialog.category, "Mountains")
    .pressKey("enter")
    .click(albumdialog.dialogSave);

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("Wonderland")
    .expect(page.cardDescription.nth(0).innerText)
    .contains("We love earth")
    .expect(Selector("button.meta-category").innerText)
    .contains("Mountains")
    .expect(Selector("button.meta-location").innerText)
    .contains("Earth");

  await album.openNthAlbum(0);

  await t.expect(album.headerTitle.innerText).contains("Wonderland");
  await t.expect(album.headerDescription.innerText).contains("We love earth");

  await menu.openPage("states");
  if (t.browser.platform === "mobile") {
    await toolbar.search("category:Mountains");
  } else {
    await toolbar.setFilter("category", "Mountains");
  }

  await t.expect(page.cardTitle.nth(0).innerText).contains("Wonderland");

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");

  await t
    .expect(albumdialog.description.value)
    .eql("We love earth")
    .expect(albumdialog.category.value)
    .eql("Mountains")
    .expect(albumdialog.location.value)
    .eql("Earth");

  await t
    .typeText(albumdialog.title, "British Columbia", { replace: true })
    .click(albumdialog.category)
    .click(albumdialog.category)
    .pressKey("ctrl+a delete")
    .click(albumdialog.description)
    .pressKey("ctrl+a delete")
    .pressKey("enter")
    .typeText(albumdialog.location, "Canada", { replace: true })
    .click(albumdialog.dialogSave);
  await menu.openPage("states");
  await toolbar.search("Canada");

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("British Columbia")
    .expect(page.cardDescription.exists)
    .notOk()
    .expect(Selector("button.meta-location").innerText)
    .notContains("Earth");

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");
  await t.expect(albumdialog.category.value).eql("");
  await t.click(albumdialog.dialogCancel);
});

test.meta("testID", "states-002").meta({ mode: "public" })("Common: Create, Edit, delete sharing link for state", async () => {
  await page.testCreateEditDeleteSharingLink("states");
});

test.meta("testID", "states-003").meta({ mode: "public" })("Common: Create/delete album-clone from state", async (t) => {
  await menu.openPage("albums");
  const AlbumCount = await album.getAlbumCount("all");
  await toolbar.search("Holiday");
  const HolidayAlbumUid = await album.getNthAlbumUid("all", 0);
  await album.openAlbumWithUid(HolidayAlbumUid);
  const InitialPhotoCountHoliday = await photo.getPhotoCount("all");
  await menu.openPage("states");
  await toolbar.search("Canada");
  const FirstStateUid = await album.getNthAlbumUid("all", 0);
  await album.openAlbumWithUid(FirstStateUid);
  const PhotoCountInState = await photo.getPhotoCount("all");
  const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
  const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
  await menu.openPage("states");
  await album.selectAlbumFromUID(FirstStateUid);
  await contextmenu.triggerContextMenuAction("clone", ["Holiday", "NotYetExistingAlbumForState"]); // NotYetExistingAlbumForState happens to be long enough to be the middle of the text box (which causes it to be removed when Holiday is added), so put it second.


  await menu.openPage("albums");
  const AlbumCountAfterCreation = await album.getAlbumCount("all");

  await t.expect(AlbumCountAfterCreation).eql(AlbumCount + 1);

  await toolbar.search("NotYetExistingAlbumForState");
  const AlbumUid = await album.getNthAlbumUid("all", 0);
  await album.openAlbumWithUid(AlbumUid);
  const PhotoCountInAlbum = await photo.getPhotoCount("all");

  await t.expect(PhotoCountInAlbum).eql(PhotoCountInState);

  await photo.checkPhotoVisibility(FirstPhotoUid, true);
  await photo.checkPhotoVisibility(SecondPhotoUid, true);
  await menu.openPage("albums");
  await album.selectAlbumFromUID(AlbumUid);
  await contextmenu.triggerContextMenuAction("delete", "");
  const AlbumCountAfterDelete = await album.getAlbumCount("all");

  await t.expect(AlbumCountAfterDelete).eql(AlbumCount);
  await album.openAlbumWithUid(HolidayAlbumUid);
  await photo.selectPhotoFromUID(FirstPhotoUid);
  await photo.selectPhotoFromUID(SecondPhotoUid);
  await contextmenu.triggerContextMenuAction("remove", "");
  const PhotoCountHolidayAfterDelete = await photo.getPhotoCount("all");

  await t.expect(PhotoCountHolidayAfterDelete).eql(InitialPhotoCountHoliday);

  await menu.openPage("states");
  await album.openAlbumWithUid(FirstStateUid);
  await photo.checkPhotoVisibility(FirstPhotoUid, true);
  await photo.checkPhotoVisibility(SecondPhotoUid, true);
});

test.meta("testID", "states-004").meta({ type: "short", mode: "public" })("Common: Set album cover from States Page", async (t) => {
  await menu.openPage("states");
  await toolbar.search("Corse");
  const CorseStateUid = await album.getAlbumUidByTitle("Corse");
  const InitialCover = await album.getAlbumCoverStyle(CorseStateUid);
  await album.openAlbumWithUid(CorseStateUid);
  const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
  const SecondPhotoPreview = await photo.getPhotoPreviewStyle(SecondPhotoUid);

  await t.expect(SecondPhotoPreview).notEql(InitialCover);

  await photoviewer.openPhotoViewer("uid", SecondPhotoUid);
  await photoviewer.triggerPhotoViewerAction("cover");
  await notifies.waitForSpecficEvent("Changes successfully saved");
  await photoviewer.triggerPhotoViewerAction("close-button");
  await menu.openPage("states");
  await toolbar.search("Corse");
  const NewCover = await album.getAlbumCoverStyle(CorseStateUid);

  await t.expect(NewCover).eql(SecondPhotoPreview);
});

test.meta("testID", "states-005").meta({ type: "short", mode: "public" })("Common: Limit title searches to British Columbia", async (t) => {
  const insidePhoto = "pqnah1f65tdjn6pz";
  const outsidePhoto = "pqmxlr12pi8arvey";

  await menu.openPage("browse");
  await toolbar.search("title:Tower*");
  await photo.checkPhotoVisibility(outsidePhoto, true);

  await album.openCollection("states", "British Columbia");
  await toolbar.searchAlbum("title:Cape*");
  await photo.checkPhotoVisibility(insidePhoto, true);

  await toolbar.searchAlbum("title:Tower*");
  await t.expect(album.emptyResults.visible).ok().expect(photo.results.count).eql(0);
  await t.click(album.clearSearchAction);
  await photo.checkPhotoVisibility(insidePhoto, true);
});
