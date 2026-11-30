import testcafeconfig from "../../testcafeconfig.json";
import Album from "../page-model/album";
import AlbumDialog from "../page-model/dialog-album";
import Menu from "../page-model/menu";
import Notifies from "../page-model/notifications";
import Photo from "../page-model/photo";
import PhotoViewer from "../page-model/photoviewer";
import Toolbar from "../page-model/toolbar";
import { helperBeforeFixture, helperBeforeEach, helperAfterEach } from "../page-model/helpers";

fixture`Test album search and header`
  .page`${testcafeconfig.url}`
  .before(helperBeforeFixture)
  .beforeEach(helperBeforeEach)
  .afterEach(helperAfterEach);

const album = new Album();
const albumDialog = new AlbumDialog();
const menu = new Menu();
const notifies = new Notifies();
const photo = new Photo();
const viewer = new PhotoViewer();
const toolbar = new Toolbar();

const albumCat = "pqmxlr23mv73aj2f";
const outsideCat = "pqmxlr6ze5u9jjig";
const tower = "pqmxlr12pi8arvey";

test.meta("testID", "albums-search-001").meta({ type: "short", mode: "public" })("Common: Keep album search scoped across reload and clear", async (t) => {
  const panorama = "ptgs0e1vf64jjs3k";
  await album.openCollection("folders", "Images");
  await photo.checkPhotoVisibility(panorama, true);
  await toolbar.searchAlbum("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);
  await photo.checkPhotoVisibility(panorama, false);
  await t.eval(() => window.location.reload());
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(toolbar.albumSearchField.value).eql("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);
  await photo.checkPhotoVisibility(panorama, false);
  await toolbar.searchAlbum("title:no-matching-picture-zzqqxx");
  await t.expect(album.emptyResults.visible).ok();
  await t.click(album.clearSearch);
  await notifies.waitForPhotosToLoad(8000);
  await photo.checkPhotoVisibility(panorama, true);
});

test.meta("testID", "albums-search-002").meta({ type: "short", mode: "public" })("Common: Sort by title and date within an album", async (t) => {
  await album.openCollection("albums", "Holiday");
  await toolbar.sortAlbum("title");
  await t.expect(photo.results.nth(0).getAttribute("data-uid")).eql(albumCat);
  await toolbar.sortAlbum("title");
  await t.expect(photo.results.nth(0).getAttribute("data-uid")).eql(tower);
  await toolbar.sortAlbum("newest");
  await t.expect(photo.results.nth(0).getAttribute("data-uid")).eql(albumCat);
  await toolbar.sortAlbum("newest");
  await t.expect(photo.results.nth(0).getAttribute("data-uid")).eql(tower);
  await t.click(toolbar.albumSortAction);
  await t.expect(toolbar.albumSortOption("newest").find(".v-list-item__append .v-icon").exists).ok();
  await t.expect(toolbar.albumSortOption("added").find(".v-list-item__append .v-icon").exists).notOk();
});

test.meta("testID", "albums-search-003").meta({ type: "short", mode: "public" })("Common: Expand a description and keep the compact album navigation usable", async (t) => {
  const initialCover = "034df4b8198eed40096e35d11a6eb8ac6f7f9773";
  const nextCover = "d6b4bae772d416d26ad2f13caa35ea06ac58792a";
  const uid = await album.createCoverFixture(`Album Header ${Date.now()}`, [albumCat, tower], initialCover);

  await menu.openPage("albums");
  await album.openAlbumWithUid(uid);
  await notifies.waitForPhotosToLoad(8000);
  await t.expect(album.headerCover.getAttribute("src")).contains(`/t/${initialCover}/`);
  await t.expect(album.headerCover.loaded).ok();
  await toolbar.triggerToolbarAction("edit");
  await t.typeText(albumDialog.description, "A long album description for the expanded header. ".repeat(45), { replace: true, paste: true });
  await t.click(albumDialog.dialogSave);
  await t.expect(album.headerDescription.clipped).ok();
  await t.click(album.headerMore).expect(album.headerDescription.clipped).notOk();
  await t.click(album.headerMore).expect(album.headerDescription.clipped).ok();
  await t.expect(toolbar.albumCoverToolbar.visible).ok();
  await viewer.openPhotoViewer("uid", tower);
  await viewer.triggerPhotoViewerAction("cover");
  await notifies.waitForSpecficEvent("Changes successfully saved", 8000);
  await viewer.triggerPhotoViewerAction("close-button");
  await t.expect(album.headerCover.getAttribute("src")).contains(`/t/${nextCover}/`);
  await t.expect(album.headerCover.loaded).ok();
  await album.openCollection("folders", "Images");
  await t.expect(toolbar.albumCoverToolbar.visible).ok();
  await t.scrollBy(0, 700);
  await t.expect(toolbar.albumCoverToolbar.exists).notOk();
  await t.expect(toolbar.albumBackLink.visible).ok().expect(toolbar.compactAlbumTitle.withText("Images").visible).ok();
});

test.meta("testID", "albums-search-004").meta({ type: "short", mode: "public" })("Common: Limit title searches to the current folder or moment", async () => {
  await menu.openPage("browse");
  await toolbar.search("title:Bonifacio*");
  await photo.checkPhotoVisibility(outsideCat, true);
  await toolbar.search("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);

  await album.openCollection("folders", "Images");
  await toolbar.searchAlbum("title:Tower*");
  await photo.checkPhotoVisibility(tower, true);
  await toolbar.searchAlbum("title:Bonifacio*");
  await photo.checkPhotoVisibility(outsideCat, false);

  await album.openCollection("moments", "France 2017");
  await toolbar.searchAlbum("title:Bonifacio*");
  await photo.checkPhotoVisibility(outsideCat, true);
  await toolbar.searchAlbum("title:Tower*");
  await photo.checkPhotoVisibility(tower, false);
});
