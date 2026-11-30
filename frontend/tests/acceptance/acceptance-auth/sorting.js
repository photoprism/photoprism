/* global fixture */
import testcafeconfig from "../../testcafeconfig.json";
import Menu from "../page-model/menu";
import Page from "../page-model/page";
import Toolbar from "../page-model/toolbar";

const menu = new Menu();
const page = new Page();
const toolbar = new Toolbar();

fixture`Test sorting after login`.page`${testcafeconfig.url}`;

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
