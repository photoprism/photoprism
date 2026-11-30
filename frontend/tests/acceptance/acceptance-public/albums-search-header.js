import testcafeconfig from "../../testcafeconfig.json";
import Album from "../page-model/album";
import Photo from "../page-model/photo";
import Toolbar from "../page-model/toolbar";
import { helperBeforeFixture, helperBeforeEach, helperAfterEach } from "../page-model/helpers";

fixture`Test album sorting`
  .page`${testcafeconfig.url}`
  .before(helperBeforeFixture)
  .beforeEach(helperBeforeEach)
  .afterEach(helperAfterEach);

const album = new Album();
const photo = new Photo();
const toolbar = new Toolbar();

const albumCat = "pqmxlr23mv73aj2f";
const tower = "pqmxlr12pi8arvey";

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
