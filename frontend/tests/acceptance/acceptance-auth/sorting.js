/* global fixture */
import testcafeconfig from "../../testcafeconfig.json";
import Menu from "../page-model/menu";
import Page from "../page-model/page";
import Toolbar from "../page-model/toolbar";

const menu = new Menu();
const page = new Page();
const toolbar = new Toolbar();

fixture`Test sorting after login and on shared albums`.page`${testcafeconfig.url}`;

test.meta("testID", "sorting-auth-001").meta({ type: "short", mode: "auth" })(
  "Common: Sort by file name after authentication",
  async (t) => {
    await page.login("admin", "photoprism");
    await menu.openPage("browse");
    await t.click(toolbar.cardsViewAction);
    await toolbar.search("name:albums-002*");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Albums / 2015");

    await toolbar.selectSort("name");
    await toolbar.expectSort("Sorted by File Name, ascending");
    await t.expect(page.cardTitle.nth(0).innerText).eql("San Diego / United States / 2015");
  }
);

test.meta("testID", "sorting-auth-002").meta({ type: "short", mode: "auth" })(
  "Common: Follow share links and sort the visitor's shared album overview",
  async (t) => {
    await toolbar.openUrl("/s/2t6124pb6d/holiday");
    await t.expect(toolbar.sharedAlbumToolbar.visible).ok().expect(toolbar.sortAction.exists).notOk();
    await toolbar.openUrl("/s/garden/garden");
    await t.expect(toolbar.sharedAlbumToolbar.visible).ok();

    await menu.openPage("albums");
    await toolbar.selectSort("added", { direction: "descending" });
    await t.expect(page.cardTitle.nth(0).innerText).eql("Garden");

    await toolbar.selectSort("added");
    await toolbar.expectSort("Sorted by Date Created, ascending");
    await t.expect(page.cardTitle.nth(0).innerText).eql("Holiday");
  }
);
