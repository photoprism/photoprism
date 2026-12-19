import { ClientFunction, RequestMock, Selector, t } from "testcafe";
import { createCoverFixture } from "./helpers";
import Menu from "./menu";
import Notifies from "./notifications";
import Toolbar from "./toolbar";

const menu = new Menu();
const notifies = new Notifies();
const toolbar = new Toolbar();

export default class Page {
  constructor() {
    this.search = Selector(".input-search input");
    this.headerTitle = Selector(".p-album-header h1");
    this.headerCover = Selector(".album-header-image").addCustomDOMProperties({
      loaded: (image) => image.complete && image.naturalWidth > 0,
    });
    this.headerDescription = Selector(".album-header-description");
    this.headerMoreAction = Selector(".album-header-more");
    this.emptyResults = Selector(".album-empty-state");
    this.clearSearchAction = Selector(".action-album-clear-search");

    // albumPath returns the path of the album page without its query.
    this.albumPath = ClientFunction(() => window.location.pathname);

    // coverStyleNumber reads a numeric CSS property from a cover region.
    this.coverStyleNumber = ClientFunction((selector, property) =>
      Number(getComputedStyle(document.querySelector(selector)).getPropertyValue(property))
    );

    // scrimDeficit measures the difference between the sampled shade and the rendered scrim behind the text.
    this.scrimDeficit = ClientFunction((selector, shadeProperty) => {
      const element = document.querySelector(selector);
      const scrim = getComputedStyle(element, "::before");
      const color = scrim.backgroundImage.match(/rgba?\((\d+), (\d+), (\d+)(?:, ([\d.]+))?\)/);
      const alpha = color && color.slice(1, 4).every((channel) => channel === "0") ? Number(color[4] ?? 1) : 0;
      return Number(getComputedStyle(element).getPropertyValue(shadeProperty)) - alpha * Number(scrim.opacity);
    });

    // toolbarBlendOffset returns how far the glass or the cover scrim of the toolbar is from the opacity its collapse calls for:
    // the glass follows the collapse, and the scrim hands over to it only in the last 30%.
    this.toolbarBlendOffset = ClientFunction((layer) => {
      const form = document.querySelector(".p-album-toolbar");
      const progress = Number(getComputedStyle(form).getPropertyValue("--album-toolbar-opacity"));
      if (layer === "glass") {
        return Number(getComputedStyle(form, "::before").opacity) - progress;
      }
      const bar = form.querySelector(".album-toolbar--cover");
      const handover = Math.min(1, Math.max(0, (progress - 0.7) / 0.3));
      return (bar ? Number(getComputedStyle(bar, "::before").opacity) : 0) - (1 - handover);
    });

    // nextFrames resolves after the page has rendered two more frames, so style changes have taken effect.
    this.nextFrames = ClientFunction(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));

    // coverRatio reads the natural aspect ratio of the loaded header image.
    this.coverRatio = ClientFunction(() => {
      const image = document.querySelector(".album-header-image");
      return image.naturalWidth / image.naturalHeight;
    });
  }

  // openCollection navigates to an album by title and waits for its photos.
  async openCollection(page, title) {
    await menu.openPage(page);
    await toolbar.search(title);
    await this.openAlbumWithUid(await this.getAlbumUidByTitle(title));
    await notifies.waitForPhotosToLoad(8000);
  }

  // expectToolbarBlend checks that the glass follows the collapse and the scrim hands over to it only in the last 30%.
  // It waits for rendered frames first, since Reduce Motion gives both layers a short transition.
  async expectToolbarBlend() {
    await this.nextFrames();
    await t.expect(this.toolbarBlendOffset("glass")).within(-0.01, 0.01, "Glass must follow the collapse");
    await t.expect(this.toolbarBlendOffset("scrim")).within(-0.01, 0.01, "Scrim must fade out only once the glass dominates");
  }

  // openMockCover opens a scrollable album whose cover, the picture file with the given hash, shows a plain fill color.
  async openMockCover(fill, hash, cardTitle) {
    const photoUids = ["pqmxlr13cfrqetk8", "pqmxlr12pi8arvey", "pqmxlr23mv73aj2f", "pqmxlr214fgxt1as", "pqmxlr21zjj8qdq6", "pqmxlr2336sct5nc"];
    const uid = await createCoverFixture(t, `Album Contrast ${Date.now()}`, photoUids, hash);
    const cover = RequestMock()
      .onRequestTo(new RegExp(`/t/${hash}/[^/]+/cover(?:\\?|$)`))
      .respond(
        `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="${fill}"/></svg>`,
        200,
        { "content-type": "image/svg+xml", "cache-control": "no-store" }
      );
    await t.addRequestHooks(cover);
    await toolbar.openUrl(`/library/albums/${uid}/view?view=cards`);
    await notifies.waitForPhotosToLoad(8000);
    await t.expect(this.headerCover.getAttribute("src")).contains(`/t/${hash}/`).expect(this.headerCover.loaded).ok();
    await t.expect(cardTitle.count).eql(photoUids.length);
  }

  // scrollToCoverMidpoint moves the toolbar halfway through its cover transition.
  async scrollToCoverMidpoint() {
    await t.eval(() => {
      const headerBottom = document.querySelector(".p-album-header").getBoundingClientRect().bottom;
      const toolbarHeight = document.querySelector(".album-toolbar--cover").offsetHeight;
      // The toolbar sticks to the viewport top once the app bar scrolls away.
      document.scrollingElement.scrollTop += Math.round(headerBottom - toolbarHeight - 115);
    });
    await t.expect(this.coverStyleNumber(".album-toolbar--cover", "--album-toolbar-opacity")).within(0.35, 0.65);
  }

  async getNthAlbumUid(type, nth) {
    if (type === "all") {
      const NthAlbum = await Selector("div.result.is-album").nth(nth).getAttribute("data-uid");
      return NthAlbum;
    } else {
      const NthAlbum = await Selector("div.type-" + type)
        .nth(nth)
        .getAttribute("data-uid");
      return NthAlbum;
    }
  }

  // getAlbumUidByTitle returns the UID of the album card matching a title.
  // Callers narrow the list with toolbar.search first. Picking an album by position is
  // unstable because the moments worker adds moment and calendar albums on a timer,
  // so a new one can sort ahead of the intended album.
  async getAlbumUidByTitle(title) {
    const Card = Selector("div.result.is-album", { timeout: 10000 }).withText(title);
    await t.expect(Card.exists).ok(`album "${title}" not found`);
    const AlbumUid = await Card.getAttribute("data-uid");
    return AlbumUid;
  }

  async getAlbumCount(type) {
    if (type === "all") {
      if (t.browser.platform === "mobile") {
        const AlbumCount = await Selector("div.result.is-album", { timeout: 8000 }).count;
        return AlbumCount;
      } else {
        const AlbumCount = await Selector("div.result.is-album", { timeout: 5000 }).count;
        return AlbumCount;
      }
    } else {
      if (t.browser.platform === "mobile") {
        const AlbumCount = await Selector("div.type-" + type, { timeout: 8000 }).count;
        return AlbumCount;
      } else {
        const AlbumCount = await Selector("div.type-" + type, { timeout: 5000 }).count;
        return AlbumCount;
      }
    }
  }

  async selectAlbumFromUID(uid) {
    await t.hover(Selector("div.result.is-album").withAttribute("data-uid", uid)).click(Selector(`.uid-${uid} .input-select`));
  }

  async toggleSelectNthAlbum(nth, type) {
    if (type === "all") {
      await t.hover(Selector("div.result.is-album", { timeout: 4000 }).nth(nth)).click(Selector("div.result.is-album .input-select").nth(nth));
    } else {
      await t.hover(Selector("div.type-" + type, { timeout: 4000 }).nth(nth)).click(Selector("div.type-" + type + " .input-select").nth(nth));
    }
  }

  async openNthAlbum(nth, type) {
    if (!type || type === "all") {
      if (await Selector("div.result.is-album").nth(nth).visible) {
        await t.click(Selector("div.result.is-album").nth(nth));
      }
    } else {
      if (await Selector("div.type-" + type).nth(nth).visible) {
        await t.click(Selector("div.type-" + type).nth(nth));
      }
    }
  }

  async openAlbumWithUid(uid) {
    await t.click(Selector("div.result.is-album").withAttribute("data-uid", uid));
  }

  async openByTitle(title) {
    // Enter submits the filter to the backend; without it the grid stays on
    // the default ordering and a freshly-added album can be pushed off-screen
    // by virtual scrolling.
    await t.typeText(this.search, title, { replace: true }).pressKey("enter");
    const card = Selector("div.result.is-album", { timeout: 10000 }).withText(title);
    await t.expect(card.exists).ok();
    await t.click(card);
    await t.expect(Selector("div.is-photo").visible).ok();
  }

  async checkAlbumVisibility(uid, visible) {
    if (visible) {
      await t.expect(Selector("div").withAttribute("data-uid", uid).visible).ok();
    } else {
      await t.expect(Selector("div").withAttribute("data-uid", uid).visible).notOk();
    }
  }

  async triggerHoverAction(mode, uidOrNth, action) {
    if (mode === "uid") {
      if (action === "share") {
        await t.hover(Selector("div.uid-" + uidOrNth));
        await t.click(Selector("div.uid-" + uidOrNth + " .action-" + action));
      } else {
        await t.hover(Selector("div.uid-" + uidOrNth));
        await t.click(Selector("div.uid-" + uidOrNth + " .input-" + action));
      }
    }
    if (mode === "nth") {
      await t.hover(Selector("div.result.is-album").nth(uidOrNth));
      await t.click(Selector(`.input-` + action));
    }
  }

  async checkHoverActionAvailability(mode, uidOrNth, action, visible) {
    if (mode === "uid") {
      await t.hover(Selector("div.result.is-album").withAttribute("data-uid", uidOrNth));
      if (visible) {
        await t.expect(Selector(`.uid-${uidOrNth} .input-` + action).visible).ok();
      } else {
        await t.expect(Selector(`.uid-${uidOrNth} .input-` + action).visible).notOk();
      }
    }
    if (mode === "nth") {
      await t.hover(Selector("div.result.is-album").nth(uidOrNth));
      if (action != "share") {
        if (visible) {
          await t.expect(Selector(`button.input-` + action).visible).ok();
        } else {
          await t.expect(Selector(`button.input-` + action).visible).notOk();
        }
      } else {
        if (visible) {
          await t.expect(Selector(`button.action-` + action).visible).ok();
        } else {
          await t.expect(Selector(`button.action-` + action).visible).notOk();
        }
      }
    }
  }

  async checkHoverActionState(mode, uidOrNth, action, set) {
    if (mode === "uid") {
      await t.hover(Selector("div").withAttribute("data-uid", uidOrNth));
      if (set) {
        await t.expect(Selector(`div.uid-${uidOrNth}`).hasClass("is-" + action)).ok();
      } else {
        await t.expect(Selector(`div.uid-${uidOrNth}`).hasClass("is-" + action)).notOk();
      }
    }
    if (mode === "nth") {
      await t.hover(Selector("div.result.is-album").nth(uidOrNth));
      if (set) {
        await t
          .expect(
            Selector("div.result.is-album")
              .nth(uidOrNth)
              .hasClass("is-" + action)
          )
          .ok();
      } else {
        await t
          .expect(
            Selector("div.result.is-album")
              .nth(uidOrNth)
              .hasClass("is-" + action)
          )
          .notOk();
      }
    }
  }

  getAlbumCardPreviewSelector(uid) {
    return Selector(`div.result.is-album[data-uid="${uid}"] .preview`);
  }

  async getAlbumCoverStyle(uid) {
    const selector = this.getAlbumCardPreviewSelector(uid);
    const style = await selector.getStyleProperty("background-image");
    return style;
  }
}
