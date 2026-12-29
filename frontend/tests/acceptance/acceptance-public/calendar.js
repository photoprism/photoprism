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

fixture`Test calendar`.page`${testcafeconfig.url}`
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

test.meta("testID", "calendar-001").meta({ type: "short", mode: "public" })("Common: View calendar", async (t) => {
  await menu.openPage("calendar");

  await t
    .expect(Selector("button").withText("May 2019").visible)
    .ok()
    .expect(Selector("button").withText("October 2019").visible)
    .ok();
});

test.meta("testID", "calendar-002").meta({ mode: "public" })("Common: Update calendar details", async (t) => {
  await menu.openPage("calendar");
  await toolbar.search("March 2014");
  const AlbumUid = await album.getNthAlbumUid("all", 0);

  await t.expect(page.cardTitle.nth(0).innerText).contains("March 2014");

  await t.click(page.cardTitle.nth(0)).typeText(albumdialog.location, "Snow", { replace: true });

  await t.expect(albumdialog.description.value).eql("").expect(albumdialog.category.value).eql("");

  await t
    .typeText(albumdialog.description, "We went to ski")
    .typeText(albumdialog.category, "Mountains")
    .pressKey("enter")
    .click(albumdialog.dialogSave);

  await t
    .expect(page.cardTitle.nth(0).innerText)
    .contains("March 2014")
    .expect(page.cardDescription.nth(0).innerText)
    .contains("We went to ski")
    .expect(Selector("button.meta-category").innerText)
    .contains("Mountains")
    .expect(Selector("button.meta-location").innerText)
    .contains("Snow");

  await album.openNthAlbum(0);

  await t.expect(album.headerTitle.innerText).contains("March 2014");
  await t.expect(album.headerDescription.innerText).contains("We went to ski");
  await menu.openPage("calendar");
  if (t.browser.platform === "mobile") {
    await toolbar.search("category:Mountains");
  } else {
    await toolbar.setFilter("category", "Mountains");
  }

  await t.expect(page.cardTitle.nth(0).innerText).contains("March 2014");

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");

  await t
    .expect(albumdialog.description.value)
    .eql("We went to ski")
    .expect(albumdialog.category.value)
    .eql("Mountains")
    .expect(albumdialog.location.value)
    .eql("Snow");

  await t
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
  await menu.openPage("calendar");
  await toolbar.search("March 2014");

  await t
    .expect(page.cardDescription.exists)
    .notOk()
    .expect(Selector("button.meta-location").exists)
    .notOk();

  await album.openAlbumWithUid(AlbumUid);
  await toolbar.triggerToolbarAction("edit");
  await t.expect(albumdialog.category.value).eql("");
  await t.click(albumdialog.dialogCancel);
});

test.meta("testID", "calendar-003").meta({ mode: "public" })(
  "Common: Create, Edit, delete sharing link for calendar",
  async () => {
    await page.testCreateEditDeleteSharingLink("calendar");
  }
);

test.meta("testID", "calendar-004").meta({ type: "short", mode: "public" })(
  "Common: Create/delete album-clone from calendar",
  async (t) => {
    await menu.openPage("albums");
    const AlbumCount = await album.getAlbumCount("all");
    await toolbar.search("Holiday");
    const HolidayAlbumUid = await album.getNthAlbumUid("all", 0);
    await album.openAlbumWithUid(HolidayAlbumUid);
    const InitialPhotoCountHoliday = await photo.getPhotoCount("all");
    await menu.openPage("calendar");
    await toolbar.search("May 2021");
    const MayCalendarUid = await album.getAlbumUidByTitle("May 2021");
    await album.openAlbumWithUid(MayCalendarUid);
    const PhotoCountInCalendar = await photo.getPhotoCount("all");
    const FirstPhotoUid = await photo.getNthPhotoUid("image", 0);
    const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
    const ThirdPhotoUid = await photo.getNthPhotoUid("image", 2);
    const FourthPhotoUid = await photo.getNthPhotoUid("image", 3);
    const FifthPhotoUid = await photo.getNthPhotoUid("image", 4);

    await menu.openPage("calendar");
    await album.selectAlbumFromUID(MayCalendarUid);
    await contextmenu.triggerContextMenuAction("clone", ["NotYetExistingAlbumForCalendar", "Holiday"]);
    await menu.openPage("albums");
    const AlbumCountAfterCreation = await album.getAlbumCount("all");

    await t.expect(AlbumCountAfterCreation).eql(AlbumCount + 1);

    await toolbar.search("NotYetExistingAlbumForCalendar");
    const AlbumUid = await album.getNthAlbumUid("all", 0);
    await album.openAlbumWithUid(AlbumUid);
    const PhotoCountInAlbum = await photo.getPhotoCount("all");

    await t.expect(PhotoCountInAlbum).eql(PhotoCountInCalendar);

    await photo.checkPhotoVisibility(FirstPhotoUid, true);
    await photo.checkPhotoVisibility(SecondPhotoUid, true);
    await menu.openPage("albums");
    await album.selectAlbumFromUID(AlbumUid);
    await contextmenu.triggerContextMenuAction("delete", "");
    if (t.browser.platform === "mobile") {
      await t.eval(() => location.reload());
    } else {
      await toolbar.triggerToolbarAction("refresh");
    }
    const AlbumCountAfterDelete = await album.getAlbumCount("all");
    await t.expect(AlbumCountAfterDelete).eql(AlbumCount);

    await album.openAlbumWithUid(HolidayAlbumUid);
    await photo.selectPhotoFromUID(FirstPhotoUid);
    await photo.selectPhotoFromUID(SecondPhotoUid);
    await photo.selectPhotoFromUID(ThirdPhotoUid);
    await photo.selectPhotoFromUID(FourthPhotoUid);
    await photo.selectPhotoFromUID(FifthPhotoUid);
    await contextmenu.triggerContextMenuAction("remove", "");
    const PhotoCountHolidayAfterDelete = await photo.getPhotoCount("all");

    await t.expect(PhotoCountHolidayAfterDelete).eql(InitialPhotoCountHoliday);

    await menu.openPage("calendar");
    await album.openAlbumWithUid(MayCalendarUid);
    await photo.checkPhotoVisibility(FirstPhotoUid, true);
    await photo.checkPhotoVisibility(SecondPhotoUid, true);
  }
);

test.meta("testID", "calendar-005").meta({ type: "short", mode: "public" })(
  "Common: Verify calendar sort options",
  async (t) => {
    await menu.openPage("calendar");
    const options = await toolbar.getSortOptions();
    await t.expect(options).eql(["Name", "Favorites", "Newest", "Location", "Recently Added"]);
  }
);

test.meta("testID", "calendar-006").meta({ type: "short", mode: "public" })(
  "Common: Set album cover from Calendar Page",
  async (t) => {
    await menu.openPage("calendar");
    await toolbar.search("October 2017");
    const OctoberCalendarUid = await album.getAlbumUidByTitle("October 2017");
    const InitialCover = await album.getAlbumCoverStyle(OctoberCalendarUid);
    await album.openAlbumWithUid(OctoberCalendarUid);
    const SecondPhotoUid = await photo.getNthPhotoUid("image", 1);
    const SecondPhotoPreview = await photo.getPhotoPreviewStyle(SecondPhotoUid);

    await t.expect(SecondPhotoPreview).notEql(InitialCover);

    await photoviewer.openPhotoViewer("uid", SecondPhotoUid);
    await photoviewer.triggerPhotoViewerAction("cover");
    await notifies.waitForSpecficEvent("Changes successfully saved");
    await photoviewer.triggerPhotoViewerAction("close-button");
    await menu.openPage("calendar");
    await toolbar.search("October 2017");
    const NewCover = await album.getAlbumCoverStyle(OctoberCalendarUid);

    await t.expect(NewCover).eql(SecondPhotoPreview);
  }
);

test.meta("testID", "calendar-007").meta({ type: "short", mode: "public" })("Common: Limit title searches to May 2021", async (t) => {
  const outsidePhoto = "pqmxlr12pi8arvey";

  await menu.openPage("browse");
  await toolbar.search("title:Tower*");
  await photo.checkPhotoVisibility(outsidePhoto, true);

  await album.openCollection("calendar", "May 2021");
  await toolbar.searchAlbum("name:20210527_111632_D23ED9AD");
  const insidePhoto = await photo.getNthPhotoUid("all", 0);
  await toolbar.searchAlbum("title:Memorial*");
  await photo.checkPhotoVisibility(insidePhoto, true);

  await toolbar.searchAlbum("title:Tower*");
  await t.expect(album.emptyResults.visible).ok().expect(photo.results.count).eql(0);
  await t.click(album.clearSearchAction);
  await photo.checkPhotoVisibility(insidePhoto, true);
});
