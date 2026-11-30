import { Selector, t } from "testcafe";
import { getTopElement, logTime, logTimeEnd } from "./helpers";

export default class Page {
  constructor() {
    this.navDrawer = Selector(".v-navigation-drawer");
    this.navActive = Selector(".v-navigation-drawer--active");
    this.navInRail = Selector(".v-navigation-drawer--rail");
    this.expandButton = Selector("div.nav-expand i");
    this.expandButtonContainer = Selector("div.nav-expand");
  }

  async openNav() {
    if (await this.navActive.visible) { // Make sure that the nav has been rendered
      if (await this.navInRail.exists) { // fail fast looking for a minimized nav
        if (await this.expandButton.exists) {
          await t.click(this.expandButton);
        } else if (await this.expandButtonContainer.exists) {
          await t.click(this.expandButton);
        }
      }
    }
  }

  // openPage opens a library page through the navigation menu.
  async openPage(page) {
    if (page === "video") {
      page = "videos";
    }
    await this.openNav();
    if (t.browser.platform === "mobile") {
      await t.wait(5000);
    }
    if (await Selector(".nav-" + page).visible) {
      await t.click(Selector(".nav-" + page));
    } else {
      if (
        page === "monochrome" ||
        page === "panoramas" ||
        page === "stacks" ||
        page === "scans" ||
        page === "review" ||
        page === "private" ||
        page === "archive"
      ) {
        if (!(await Selector("div.v-list-group--open a.nav-browse").visible)) {
          await t.click(Selector("div.nav-browse .mdi-chevron-down"));
        }
      } else if (page === "live" || page === "videos") {
        await t.click(Selector("div.nav-video.v-list-group__header .v-list-item__append"));
      } else if (page === "states") {
        if (!(await Selector("div.v-list-group--open a.nav-places").visible)) {
          await t.click(Selector("div.nav-places .mdi-chevron-down"));
        }
      } else if (page === "originals" || page === "hidden" || page === "errors") {
        if (!(await Selector("div.v-list-group--open a.nav-library").visible)) {
          await t.click(Selector("div.nav-library .mdi-chevron-down"));
        }
      } else if (page === "about" || page === "feedback" || page === "license") {
        if (!(await Selector("div.v-list-group--open a.nav-settings").visible)) {
          await t.click(Selector("div.nav-settings .mdi-chevron-down"));
        }
      }
      await t.click(Selector(".nav-" + page));
    }
  }

  async checkMenuItemAvailability(page, visible) {
    if (t.browser.platform === "mobile") {
      await t.wait(5000);
    }
    await this.openNav();
    if (t.browser.platform === "mobile") {
      await t.wait(5000);
    }
    if (
      page === "monochrome" ||
      page === "panoramas" ||
      page === "stacks" ||
      page === "scans" ||
      page === "review" ||
      page === "private" ||
      page === "archive"
    ) {
      if (
        !(await Selector("div.v-list-group--open div.nav-browse", { timeout: 15000 }).visible) &
        (await Selector("div.nav-browse .mdi-chevron-down", { timeout: 15000 }).visible)
      ) {
        await t.click(Selector("div.nav-browse .mdi-chevron-down", { timeout: 15000 }));
      }
    } else if (page === "live") {
      if (await Selector(".nav-video").visible) {
        if (
          !(await Selector("div.v-list-group--open div.nav-video").visible) &
          (await Selector("div.nav-video .mdi-chevron-down", { timeout: 15000 }).visible)
        ) {
          await t.click(Selector("div.nav-video .mdi-chevron-down"));
        }
      }
    } else if (page === "states") {
      if (await Selector(".nav-places").visible) {
        if (
          !(await Selector("div.v-list-group--open div.nav-places").visible) &
          (await Selector("div.nav-places .mdi-chevron-down", { timeout: 15000 }).visible)
        ) {
          await t.click(Selector("div.nav-places .mdi-chevron-down"));
        }
      }
    } else if (page === "originals" || page === "hidden" || page === "errors") {
      if (await Selector(".nav-library").visible) {
        if (!(await Selector("div.v-list-group--open div.nav-library").visible)) {
          if (await Selector("div.nav-library .mdi-chevron-down").visible) {
            await t.click(Selector("div.nav-library .mdi-chevron-down"));
          }
        }
      }
    } else if (page === "abouts" || page === "feedback" || page === "license" || page === "admin-users" || page === "services") {
      if (await Selector(".nav-settings").visible) {
        if (
          !(await Selector("div.v-list-group--open div.nav-settings").visible) &
          (await Selector("div.nav-settings .mdi-chevron-down", { timeout: 15000 }).visible)
        ) {
          await t.click(Selector("div.nav-settings .mdi-chevron-down"));
        }
      }
    }

    if (visible) {
      await t.expect(Selector(".nav-" + page).visible).ok();
    } else if (page === "services") {
      // Services is rendered with v-if, so it is absent (not merely hidden) when the role lacks
      // the permission; assert absence directly instead of waiting out the visibility timeout.
      await t.expect(Selector(".nav-" + page).exists).notOk();
    } else {
      await t.expect(Selector(".nav-" + page).visible).notOk();
    }
  }
}
