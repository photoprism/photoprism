import { ClientFunction, Selector, t } from "testcafe";
import { RequestLogger } from "testcafe";
import Menu from "./menu";
import Album from "./album";
import Toolbar from "./toolbar";
import ContextMenu from "./context-menu";
import ShareDialog from "./dialog-share";
import Photo from "./photo";
import PhotoViewer from "./photoviewer";

const logger = RequestLogger(/http:\/\/localhost:2343\/api\/v1\/*/, {
  logResponseHeaders: true,
  logResponseBody: true,
});

const menu = new Menu();
const album = new Album();
const toolbar = new Toolbar();
const contextmenu = new ContextMenu();
const sharedialog = new ShareDialog();
const photoHelper = new Photo();
const photoviewerHelper = new PhotoViewer();

export default class Page {
  constructor() {
    this.selectOption = Selector('div[role="option"]', { timeout: 15000 });
    this.cardTitle = Selector("button.action-title-edit", { timeout: 7000 });
    // cardTitleOrder returns the given card titles in the order the page shows them.
    this.cardTitleOrder = ClientFunction((titles) =>
      Array.from(document.querySelectorAll("button.action-title-edit"))
        .map((title) => title.innerText.trim())
        .filter((title) => titles.includes(title))
    );
    this.cardDescription = Selector("button.meta-description", { timeout: 7000 });
    this.cardCaption = Selector("button.meta-caption", { timeout: 7000 });
    this.cardLocation = Selector("button.action-location", { timeout: 7000 });
    this.cardTaken = Selector("button.action-open-date", { timeout: 7000 });
    this.usernameInput = Selector(".input-username input", { timeout: 7000 });
    this.passwordInput = Selector(".input-password input", { timeout: 7000 });
    this.passcodeInput = Selector(".input-code input", { timeout: 7000 });
    this.togglePasswordMode = Selector(".v-field__append-inner", { timeout: 7000 });
    this.loginAction = Selector(".action-confirm", { timeout: 7000 });
    this.snackbar = Selector(".v-snackbar__content");
  }

  // chooseSortSelect opens a form sort select and clicks the name of an option, or one of its arrows ("default" or "reversed").
  async chooseSortSelect(field, value, direction) {
    await t.click(field);
    const menu = Selector(".p-sort-select__menu", { timeout: 7000 });
    const target = direction
      ? menu.find(`button[data-sort="${value}"][data-direction="${direction}"]`)
      : menu.find(`.v-list-item[data-sort="${value}"]`);
    await t.click(target).expect(menu.visible).notOk();
  }

  async login(username, password, handleTMR = true) {
    await t
      .typeText(Selector(".input-username input"), username, { replace: true })
      .typeText(Selector(".input-password input"), password, { replace: true })
      .click(Selector(".action-confirm"));
    if (handleTMR) {
      if (await Selector(".p-notify--error").withText("Too many requests").exists) {
        console.log("Rate Limiting recovery in progress, test may be slowed by 1 minute");
        let counter = 0;
        while (await Selector(".p-notify--error").withText("Too many requests").exists) {
          if (counter === 62) {
            break;
          }
          await t.click(Selector(".p-notify__close"));
          await t.wait(1000);
          await t.click(Selector(".action-confirm"));
          counter++;
        }
      }
    }
  }

  async logout() {
    await menu.openNav();
    await t.hover(Selector("div.nav-user-avatar"));
    await t.click(Selector(".nav-user-menu__content .action-logout"));
    // Waits for the redirect to the login page, so that a test ending here does not leave it pending.
    await t.expect(this.usernameInput.visible).ok();
  }

  async openAccount() {
    await t.hover(Selector("div.nav-user-avatar"));
    await t.click(Selector(".nav-user-menu__content .action-account"));
  }

  // cardTitleNotIn returns the card titles whose UID is not in the given list.
  cardTitleNotIn(uids) {
    return this.cardTitle.filter((title) => !uids.includes(title.getAttribute("data-uid")), { uids });
  }

  async clickCardTitleOfUID(uid) {
    await t.click(Selector('div[data-uid="' + uid + '"] button.action-title-edit'));
  }

  async clickCardImageLabelOfUID(uid) {
    await t.click(Selector('div[data-uid="' + uid + '"] button.meta-image'));
  }

  async testCreateEditDeleteSharingLink(type) {
    await menu.openPage(type);
    const FirstAlbum = await album.getNthAlbumUid("all", 0);
    await album.triggerHoverAction("uid", FirstAlbum, "select");
    await contextmenu.checkContextMenuCount("1");
    await contextmenu.triggerContextMenuAction("share", "", "");
    const InitialUrl = await sharedialog.linkUrl.value;
    const InitialSecret = await sharedialog.linkSecretInput.value;
    const InitialExpire = await Selector(".input-expires .v-select__selection-text").innerText;
    await t
      .expect(InitialUrl)
      .notContains("secretfortesting")
      .expect(InitialExpire)
      .contains("Never")
      .typeText(sharedialog.linkSecretInput, "secretForTesting", { replace: true })
      .click(sharedialog.linkExpireInput, { speed: 0.5 })
      .click(Selector("div").withText("After 1 day").parent('div[role="option"]'))
      .click(sharedialog.dialogSave)
      .click(sharedialog.dialogClose);
    await contextmenu.clearSelection();
    await album.openAlbumWithUid(FirstAlbum);
    await toolbar.triggerToolbarAction("share", "");
    const ExpireAfterChange = await Selector(".input-expires .v-select__selection-text").innerText;
    const UrlAfterChange = await sharedialog.linkUrl.value;
    await t
      .expect(UrlAfterChange)
      .contains("secretfortesting")
      .expect(ExpireAfterChange)
      .contains("After 1 day")
      .typeText(sharedialog.linkSecretInput, InitialSecret, { replace: true })
      .click(sharedialog.linkExpireInput, { speed: 0.5 })
      .click(Selector("div").withText("Never").parent('div[role="option"]'))
      .click(sharedialog.dialogSave)
      .click(sharedialog.expandLink);
    const LinkCount = await Selector(".action-url").count;
    await t.click(sharedialog.addLink);
    const LinkCountAfterAdd = await Selector(".action-url").count;
    await t
      .expect(LinkCountAfterAdd)
      .eql(LinkCount + 1)
      .click(sharedialog.expandLink)
      .click(sharedialog.deleteLink);
    const LinkCountAfterDelete = await Selector(".action-url").count;
    await t
      .expect(LinkCountAfterDelete)
      .eql(LinkCountAfterAdd - 1)
      .click(sharedialog.dialogClose);
    await menu.openPage(type);
    if (t.browser.platform === "mobile") {
      await t.eval(() => location.reload());
    } else {
      await toolbar.triggerToolbarAction("refresh");
    }
    await album.triggerHoverAction("uid", FirstAlbum, "share");
    await t.click(sharedialog.deleteLink);
  }

  async validateDownloadRequest(request, filename, extension) {
    const downloadedFileName = request.headers["content-disposition"];
    await t
      .expect(request.statusCode === 200)
      .ok()
      .expect(downloadedFileName)
      .contains(filename)
      .expect(downloadedFileName)
      .contains(extension);
    await logger.clear();
  }

  // testSetAlbumCover sets a new album cover from the viewer and checks that the album card shows it.
  // Pass albumTitle to test a specific album from the fixture instead of the first suitable one,
  // e.g. on pages whose albums background workers may add or reorder while the tests run.
  async testSetAlbumCover(pageName, albumTitle = "") {
    await menu.openPage(pageName);

    const maxAlbumsToCheck = albumTitle ? 1 : 5; // Limit checking to avoid infinite loops
    let foundSuitableAlbum = false;

    for (let i = 0; i < maxAlbumsToCheck; i++) {
      await this.openAlbumsPage(pageName, albumTitle);

      let albumCard = Selector("div.result.is-album").nth(i);

      if (albumTitle) {
        const albumTitleButton = Selector("button.action-title-edit").withAttribute("title", albumTitle);
        await t.expect(albumTitleButton.exists).ok(`Could not find album "${albumTitle}" on ${pageName} page.`);
        const titleUid = await albumTitleButton.getAttribute("data-uid");
        albumCard = Selector("div.result.is-album").withAttribute("data-uid", titleUid);
      }

      if (!(await albumCard.exists)) {
        break; // Stop if there are no more albums
      }

      const AlbumUid = await albumCard.getAttribute("data-uid");
      if (!AlbumUid) {
        continue; // Skip to next album if UID is missing
      }

      const initialCoverStyle = await album.getAlbumCoverStyle(AlbumUid);
      await t
        .expect(initialCoverStyle !== undefined)
        .ok(`Could not get initial cover style for album ${AlbumUid} on ${pageName} page.`);

      await album.openAlbumWithUid(AlbumUid);

      const photoCount = await photoHelper.getPhotoCount("all");

      if (photoCount > 1) {
        let foundCoverCandidate = false;
        let CoverPhotoUid = null;
        let expectedCoverStyle = null;
        for (let photoIdx = 0; photoIdx < photoCount; photoIdx++) {
          const candidatePhotoUid = await photoHelper.getNthPhotoUid("all", photoIdx);
          const candidateCoverStyle = await photoHelper.getPhotoPreviewStyle(candidatePhotoUid);
          if (candidateCoverStyle !== initialCoverStyle) {
            CoverPhotoUid = candidatePhotoUid;
            expectedCoverStyle = candidateCoverStyle;
            foundCoverCandidate = true;
            break;
          }
        }
        if (!foundCoverCandidate) {
          await menu.openPage(pageName);
          continue;
        }
        foundSuitableAlbum = true;

        await photoviewerHelper.openPhotoViewer("uid", CoverPhotoUid);
        await photoviewerHelper.checkPhotoViewerActionAvailability("cover", true);
        await photoviewerHelper.triggerPhotoViewerAction("cover");
        await t.wait(500);
        await photoviewerHelper.triggerPhotoViewerAction("close-button");

        await this.openAlbumsPage(pageName, albumTitle);

        const newCoverStyle = await album.getAlbumCoverStyle(AlbumUid);
        await t
          .expect(newCoverStyle !== undefined)
          .ok(`Could not get new cover style for album ${AlbumUid} on ${pageName} page after setting cover.`);

        await t
          .expect(newCoverStyle)
          .notEql(
            initialCoverStyle,
            `Album card cover background image should change (Album: ${AlbumUid}, Initial: ${initialCoverStyle}, New: ${newCoverStyle})`
          )
          .expect(newCoverStyle)
          .eql(
            expectedCoverStyle,
            `Album card cover background image URL should match the thumbnail (Album: ${AlbumUid}, Expected: ${expectedCoverStyle}, Actual: ${newCoverStyle})`
          );
        break;
      }
    }

    await t
      .expect(foundSuitableAlbum)
      .ok(
        albumTitle
          ? `Album "${albumTitle}" on ${pageName} page has no photo that can become its new cover.`
          : `Failed to find any album with more than 1 photo within the first ${maxAlbumsToCheck} albums on ${pageName} page.`
      );
  }

  // openAlbumsPage opens an album overview page and, if a title is passed, searches for that album.
  async openAlbumsPage(pageName, albumTitle = "") {
    await menu.openPage(pageName);

    if (albumTitle) {
      await toolbar.search(albumTitle);
    }

    await t.wait(500); // Wait for page potentially loading
  }
}
