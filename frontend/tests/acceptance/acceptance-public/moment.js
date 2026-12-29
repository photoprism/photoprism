import { Selector } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Menu from "../page-model/menu";
import Album from "../page-model/album";
import Toolbar from "../page-model/toolbar";
import ContextMenu from "../page-model/context-menu";
import Photo from "../page-model/photo";
import Page from "../page-model/page";
import AlbumDialog from "../page-model/dialog-album";
import PhotoViewer from "../page-model/photoviewer";
import Notifies from "../page-model/notifications";
import { helperBeforeFixture, helperBeforeEach, helperAfterEach } from "../page-model/helpers";

fixture`Test moments`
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
const albumdialog = new AlbumDialog();
const photoviewer = new PhotoViewer();
const notifies = new Notifies();

test.meta("testID", "moments-001").meta({ mode: "public" })("Common: Update moment details", async (t) => {
  await menu.openPage("moments");
  await toolbar.search("Nature");
  const AlbumUid = await album.getNthAlbumUid("all", 0);

  await t.expect(page.cardTitle.nth(0).innerText).contains("Nature");

  await t.click(page.cardTitle.nth(0));

  await t
    .expect(albumdialog.title.value)
    .eql("Nature & Landscape")
    .expect(albumdialog.location.value)
    .eql("")
    .expect(albumdialog.description.value)
    .eql("")
    .expect(albumdialog.category.value)
    .eql("");

  await t
    .typeText(albumdialog.title, "Winter", { replace: true })
    .typeText(albumdialog.location, "Snow-Land", { replace: true })
    .typeText(albumdialog.description, "We went to ski")
    .typeText(albumdialog.category, "Mountains")
    .pressKey("enter")
    .click(albumdialog.dialogSave);

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("Winter")
    .expect(page.cardDescription.nth(0).innerText)
    .contains("We went to ski")
    .expect(Selector("button.meta-category").innerText)
    .contains("Mountains")
    .expect(Selector("button.meta-location").innerText)
    .contains("Snow-Land");

  await album.openNthAlbum(0);

  await t.expect(album.headerTitle.innerText).contains("Winter");
  await t.expect(album.headerDescription.innerText).contains("We went to ski");

  await menu.openPage("moments");
  if (t.browser.platform === "mobile") {
    await toolbar.search("category:Mountains");
  } else {
    await toolbar.setFilter("category", "Mountains");
  }

  await t.expect(page.cardTitle.nth(0).innerText).contains("Winter");

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");

  await t
    .expect(albumdialog.description.value)
    .eql("We went to ski")
    .expect(albumdialog.category.value)
    .eql("Mountains")
    .expect(albumdialog.location.value)
    .eql("Snow-Land");

  await t
    .typeText(albumdialog.title, "Nature & Landscape", { replace: true })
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
  await menu.openPage("moments");
  await toolbar.search("Nature");

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("Nature & Landscape")
    .expect(page.cardDescription.exists)
    .notOk()
    .expect(Selector("button.meta-location").exists)
    .notOk();

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");
  await t.expect(albumdialog.category.value).eql("");
  await t.click(albumdialog.dialogCancel);
});

test.meta("testID", "moments-002").meta({ mode: "public" })(
  "Common: Create, Edit, delete sharing link for moment",
  async () => {
    await page.testCreateEditDeleteSharingLink("moments");
  }
);

test.meta("testID", "moments-003").meta({ mode: "public" })(
  "Common: Create/delete album-clone from moment",
  async (t) => {
    await menu.openPage("albums");
    const AlbumCount = await album.getAlbumCount("all");
    await toolbar.search("Holiday");
    const HolidayAlbumUid = await album.getNthAlbumUid("all", 0);
    await album.openAlbumWithUid(HolidayAlbumUid);
    const InitialPhotoCountHoliday = await photo.getPhotoCount("all");
    await menu.openPage("moments");
    await toolbar.search("Greece 2019");
    const GreeceMomentUid = await album.getAlbumUidByTitle("Greece 2019");
    await album.openAlbumWithUid(GreeceMomentUid);
    const PhotoCountInMoment = await photo.getPhotoCount("all");
    const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
    const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
    const ThirdPhotoUid = await photo.getNthPhotoUid("image", 2);
    const FourthPhotoUid = await photo.getNthPhotoUid("image", 3);
    const FifthPhotoUid = await photo.getNthPhotoUid("image", 4);
    const SixthPhotoUid = await photo.getNthPhotoUid("image", 5);
    const SeventhPhotoUid = await photo.getNthPhotoUid("image", 6);
    await menu.openPage("moments");
    await album.selectAlbumFromUID(GreeceMomentUid);
    await contextmenu.triggerContextMenuAction("clone", ["Holiday", "NotYetExistingAlbumForMoment"]); // NotYetExistingAlbumForMoment happens to be long enough to be the middle of the text box (which causes it to be removed when Holiday is added), so put it second.
    await menu.openPage("albums");
    const AlbumCountAfterCreation = await album.getAlbumCount("all");

    await t.expect(AlbumCountAfterCreation).eql(AlbumCount + 1);

    await toolbar.search("NotYetExistingAlbumForMoment");
    const AlbumUid = await album.getNthAlbumUid("all", 0);
    await album.openAlbumWithUid(AlbumUid);
    const PhotoCountInAlbum = await photo.getPhotoCount("all");

    await t.expect(PhotoCountInAlbum).eql(PhotoCountInMoment);

    await photo.checkPhotoVisibility(FirstPhotoUid, true);
    await photo.checkPhotoVisibility(SecondPhotoUid, true);
    await menu.openPage("albums");
    await album.selectAlbumFromUID(AlbumUid);
    await contextmenu.triggerContextMenuAction("delete", "");
    const AlbumCountAfterDelete = await album.getAlbumCount("all");

    await album.openAlbumWithUid(HolidayAlbumUid);
    await photo.selectPhotoFromUID(FirstPhotoUid);
    await photo.selectPhotoFromUID(SecondPhotoUid);
    await photo.selectPhotoFromUID(ThirdPhotoUid);
    await photo.selectPhotoFromUID(FourthPhotoUid);
    await photo.selectPhotoFromUID(FifthPhotoUid);
    await photo.selectPhotoFromUID(SixthPhotoUid);
    await photo.selectPhotoFromUID(SeventhPhotoUid);
    await contextmenu.triggerContextMenuAction("remove", "");

    const PhotoCountHolidayAfterDelete = await photo.getPhotoCount("all");

    await t.expect(PhotoCountHolidayAfterDelete).eql(InitialPhotoCountHoliday);

    await t.expect(AlbumCountAfterDelete).eql(AlbumCount);

    await menu.openPage("moments");
    await album.openAlbumWithUid(GreeceMomentUid);
    await photo.checkPhotoVisibility(FirstPhotoUid, true);
    await photo.checkPhotoVisibility(SecondPhotoUid, true);
  }
);

test.meta("testID", "moments-004").meta({ type: "short", mode: "public" })(
  "Common: Verify moment sort options",
  async (t) => {
    await menu.openPage("moments");
    const options = await toolbar.getSortOptions();
    await t.expect(options).eql(["Name", "Favorites", "Newest", "Location", "Recently Added"]);
  }
);

test.meta("testID", "moments-005").meta({ type: "short", mode: "public" })(
  "Common: Set album cover from Moments Page",
  async (t) => {
    await menu.openPage("moments");
    await toolbar.search("France 2017");
    const FranceMomentUid = await album.getAlbumUidByTitle("France 2017");
    const InitialCover = await album.getAlbumCoverStyle(FranceMomentUid);
    await album.openAlbumWithUid(FranceMomentUid);
    const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
    const SecondPhotoPreview = await photo.getPhotoPreviewStyle(SecondPhotoUid);

    await t.expect(SecondPhotoPreview).notEql(InitialCover);

    await photoviewer.openPhotoViewer("uid", SecondPhotoUid);
    await photoviewer.triggerPhotoViewerAction("cover");
    await notifies.waitForSpecficEvent("Changes successfully saved");
    await photoviewer.triggerPhotoViewerAction("close-button");
    await menu.openPage("moments");
    await toolbar.search("France 2017");
    const NewCover = await album.getAlbumCoverStyle(FranceMomentUid);

    await t.expect(NewCover).eql(SecondPhotoPreview);
  }
);

test.meta("testID", "moments-006").meta({ type: "short", mode: "public" })("Common: Limit title searches to the France 2017 moment", async (t) => {
  const outsidePhoto = "pqmxlr12pi8arvey";

  await menu.openPage("browse");
  await toolbar.search("title:Tower*");
  await photo.checkPhotoVisibility(outsidePhoto, true);

  await album.openCollection("moments", "France 2017");
  await toolbar.searchAlbum("name:20171017_140149_58DB9BBE");
  const insidePhoto = await photo.getNthPhotoUid("all", 0);
  await toolbar.searchAlbum("title:Penta*");
  await photo.checkPhotoVisibility(insidePhoto, true);
  await toolbar.searchAlbum("title:Tower*");
  await t.expect(album.emptyResults.visible).ok();
  await photo.checkPhotoVisibility(outsidePhoto, false);
});

test.meta("testID", "moments-007").meta({ type: "short", mode: "public" })("Common: Show a wide moment cover without an assigned cover file", async (t) => {
  const moments = await t.request({ url: `${testcafeconfig.api}albums?count=1&type=moment`, method: "get" });
  await t.expect(moments.status).eql(200).expect(moments.body.length).eql(1).expect(moments.body[0].Thumb).eql("");
  const moment = moments.body[0].UID;

  await toolbar.openUrl(`/library/moments/${moment}/view`);
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/albums/${moment}/t/`).expect(album.headerCover.getAttribute("src")).contains("/cover");
  await t.expect(album.headerCover.loaded).ok();
  await t.expect(album.coverRatio()).within(2.9, 3.1);
});
