import { Selector, t } from "testcafe";
import Notifies from "../page-model/notifications";
import testcafeconfig from "../../testcafeconfig.json";
const notifies = new Notifies();

export default class Page {
  // constructor initializes the toolbar selectors.
  constructor() {
    this.view = Selector("div.p-view-select");
    this.camera = Selector("div.p-camera-select");
    this.countries = Selector("div.p-countries-select");
    this.sortAction = Selector("button.action-sort");
    this.sortMenu = Selector(".p-sort-menu__list").filterVisible();
    this.mediaType = Selector("div.p-media-type-select");
    this.mediaTypeInput = this.mediaType.find('input:not([type="hidden"])');
    this.mediaTypeValue = this.mediaType.find(".v-select__selection-text");
    this.year = Selector("div.p-year-select");
    this.searchFiltersAction = Selector(".input-search .action-search-filters");
    this.sharedAlbumToolbar = Selector(".p-album-toolbar");
    this.search1 = Selector("div.input-search input");
    this.toolbarTitle = Selector("#p-navigation div.v-toolbar-title");
    this.toolbarSecondTitle = Selector("header.v-toolbar div.v-toolbar-title");
    this.openMobileToolbar = Selector("button.mobile-menu-trigger");
    this.cardsViewAction = Selector("button.action-view-cards");
    this.mosaicViewAction = Selector("button.action-view-mosaic");
    this.listViewAction = Selector("button.action-view-list");
    this.albumSearchAction = Selector(".action-album-search");
    this.albumSearchInput = Selector(".album-search-field input");
    this.albumSortAction = Selector(".action-album-sort");
    this.albumViewAction = Selector(".action-album-view");
    this.albumCoverToolbar = Selector(".album-toolbar--cover");
    this.albumBackAction = Selector(".album-back-link");
    this.compactAlbumTitle = Selector(".album-breadcrumb-title");
    this.searchClearAction = Selector("div.input-search .v-field__clearable", { timeout: 7000 });
  }

  // searchAlbum submits a query through the search field of the current album.
  async searchAlbum(query) {
    if (!(await this.albumSearchInput.visible)) {
      await t.click(this.albumSearchAction);
    }
    await t.typeText(this.albumSearchInput, query, { replace: true }).pressKey("enter");
    await notifies.waitForSearchToFinish(8000);
  }

  // albumSortOption returns the given album sort menu item.
  albumSortOption(order) {
    return Selector(`.action-album-sort-${order}`);
  }

  // sortAlbum selects an ordering for the current album.
  async sortAlbum(order) {
    await t.click(this.albumSortAction).click(this.albumSortOption(order));
    await notifies.waitForPhotosToLoad(8000);
  }

  // openUrl follows a direct link to the fixture.
  async openUrl(path) {
    await t.navigateTo(new URL(path, testcafeconfig.url).href);
  }

  // openFilters expands the photo search filters.
  async openFilters() {
    if ((await this.searchFiltersAction.getAttribute("aria-expanded")) !== "true") {
      await t.click(this.searchFiltersAction);
    }
    await t.expect(this.searchFiltersAction.getAttribute("aria-expanded")).eql("true");
  }

  // openSortMenu waits for available results before opening the menu.
  async openSortMenu() {
    await t.expect(this.sortAction.hasAttribute("disabled")).notOk();
    await t.click(this.sortAction).expect(this.sortMenu.exists).ok();
  }

  // selectSort clicks a sort row or its direction button and waits for a changed search.
  async selectSort(value, { direction, search = true } = {}) {
    if (search) {
      await notifies.closeAllEventPopups();
    }
    const option = direction
      ? this.sortMenu.find(`button[data-sort="${value}"][data-direction="${direction}"]`)
      : this.sortMenu.find(`[role="button"][data-sort="${value}"]`);
    await this.openSortMenu();
    await t.click(option).expect(this.sortMenu.exists).notOk();
    if (search) {
      await notifies.waitForSearchToFinish(7000);
    }
  }

  // getSortOptions returns the visible sort labels in menu order.
  async getSortOptions() {
    await this.openSortMenu();
    const items = this.sortMenu.find('[role="button"][data-sort] .v-list-item-title').filterVisible();
    const labels = [];
    const count = await items.count;
    for (let index = 0; index < count; index++) {
      labels.push(await items.nth(index).innerText);
    }
    await t.hover(this.search1).pressKey("esc").expect(this.sortMenu.exists).notOk();
    return labels;
  }

  // expectSort verifies the sort button tooltip.
  async expectSort(label) {
    await t.expect(this.sortAction.getAttribute("title")).eql(label);
  }

  async checkToolbarActionAvailability(action, visible) {
    if (
      (t.browser.platform === "mobile") &
      (action !== "edit") &
      (action !== "share") &
      (action !== "add") &
      (action !== "show-all") &
      (action !== "show-important")
    ) {
      if (await this.openMobileToolbar.exists) {
        await t.click(this.openMobileToolbar);
      }
      await this.checkMobileMenuActionAvailability(action, visible);
      await t.click(Selector("#photoprism"), { offsetX: 1, offsetY: 1 });
    } else if (visible) {
      if (
        action === "delete-all" ||
        action === "view-mosaic" ||
        action === "view-list" ||
        action === "view-cards" ||
        action === "add" ||
        action === "show-hidden" ||
        action === "show-all" ||
        action === "show-important"
      ) {
        await t.expect(Selector("button.action-" + action).visible).ok();
      } else {
        await t.hover(Selector("button.action-menu__btn"));
        await t.expect(Selector("div.action-" + action).visible).ok();
      }
    } else {
      if (
        action === "delete-all" ||
        action === "view-mosaic" ||
        action === "view-list" ||
        action === "view-cards" ||
        action === "add" ||
        action === "show-hidden" ||
        action === "show-all" ||
        action === "show-important"
      ) {
        await t.expect(Selector("button.action-" + action).visible).notOk();
      } else {
        await t.hover(Selector("button.action-menu__btn"));
        await t.expect(Selector("div.action-" + action).visible).notOk();
      }
    }
  }

  async checkMobileMenuActionAvailability(action, visible) {
    if (
      (action !== "login") &
      (action !== "logout") &
      (action !== "reload") &
      (action !== "logs") &
      (action !== "upload") &
      (action !== "settings")
    ) {
      if (visible) {
        await t.expect(Selector("#mobile-menu div.nav-" + action).visible).ok();
      } else {
        await t.expect(Selector("#mobile-menu div.nav-" + action).visible).notOk();
      }
    } else {
      if (visible) {
        await t.expect(Selector("#mobile-menu a.nav-" + action).visible).ok();
      } else {
        await t.expect(Selector("#mobile-menu a.nav-" + action).visible).notOk();
      }
    }
  }

  async triggerMobileMenuAction(action) {
    if (
      (action !== "login") &
      (action !== "logout") &
      (action !== "reload") &
      (action !== "logs") &
      (action !== "upload") &
      (action !== "settings")
    ) {
      await t.click(Selector("#mobile-menu div.nav-" + action + " a"));
    } else {
      await t.click(Selector("#mobile-menu a.nav-" + action));
    }
  }

  async triggerToolbarAction(action) {
    if (action.startsWith("view-") && (await this.albumViewAction.visible)) {
      await t.click(this.albumViewAction).click(Selector(`.v-list-item.action-${action}`));
      return;
    }
    if (
      (t.browser.platform === "mobile") &
      (action !== "edit") &
      (action !== "share") &
      (action !== "add")
    ) {
      if (await this.openMobileToolbar.exists) {
        await t.click(this.openMobileToolbar);
      }
      if (await this.openMobileToolbar.exists) {
        await t.click(this.openMobileToolbar);
      }
      await t.click(Selector("button.nav-menu-" + action));
    } else {
      if (
        action === "delete-all" ||
        action === "view-mosaic" ||
        action === "view-list" ||
        action === "view-cards" ||
        action === "add" ||
        action === "show-hidden"
      ) {
        await t.click(Selector("button.action-" + action));
      } else {
        await t.hover(Selector("button.action-menu__btn"));
        await t.click(Selector("div.action-" + action));
        if (action === "delete") {
          await t.click(Selector("button.action-confirm"));
        }
      }
    }
  }

  async search(term, wait = true) {
    await notifies.closeAllEventPopups();

    await t.click(this.search1).typeText(this.search1, term, { replace: true }).pressKey("enter");
    if (wait) {
      await notifies.waitForSearchToFinish(7000);
    }
  }

  // setFilter selects an option from the expanded search filters.
  async setFilter(filter, option) {
    let field;

    switch (filter) {
      case "view":
        field = this.view;
        break;
      case "camera":
        field = this.camera;
        break;
      case "type":
        field = this.mediaType;
        break;
      case "year":
        field = this.year;
        break;
      case "countries":
        field = this.countries;
        break;
      case "category":
        field = Selector("div.p-category-select");
        break;
      default:
        throw "unknown filter";
    }
    if (filter === "type" || filter === "year") {
      await notifies.closeAllEventPopups();
    }
    await this.openFilters();
    await t.click(field);

    if (option) {
      const options = Selector('div[role="option"]');
      await t.click(filter === "type" || filter === "year" ? options.withExactText(option) : options.withText(option));
    } else {
      await t.click(Selector('div[role="option"]').nth(1));
    }

    if ((await this.searchFiltersAction.getAttribute("aria-expanded")) === "true") {
      await t.click(this.searchFiltersAction);
    }
    if (filter === "type" || filter === "year") {
      await notifies.waitForSearchToFinish(7000);
    }
  }
}
