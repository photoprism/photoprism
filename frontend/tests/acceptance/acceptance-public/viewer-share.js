import { ClientFunction, RequestMock, Role, Selector } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import Photo from "../page-model/photo";
import PhotoViewer from "../page-model/photoviewer";
import Toolbar from "../page-model/toolbar";
import Page from "../page-model/page";

fixture`Share from the photo viewer`.page`${testcafeconfig.url}`;

const page = new Page();
const photo = new Photo();
const viewer = new PhotoViewer();
const toolbar = new Toolbar();
// viewControl is the view switch, a button per view or the View menu on small screens.
const viewControl = Selector("button.action-view, button.action-view-cards");
const lightbox = Selector(".p-lightbox__pswp");
const menu = Selector(".action-menu--lightbox.v-overlay--active");
const shareItem = menu.find(".action-share");
const downloadItem = menu.find(".action-download");
const progress = Selector(".p-lightbox-share-progress");
const confirmDialog = Selector(".p-confirm-dialog.v-overlay--active").withText("The file is ready. Share it now?");
const error = Selector(".p-notify__text").withText("Failed to share file");
const browse = "/library/browse";
// The CE SQLite acceptance fixture contains this share link and its British Columbia album.
const shareLink = "/s/jxoux5ub1e/british-columbia-canada";
const admin = Role(testcafeconfig.url, async (t) => {
  await page.login("admin", "photoprism");
  await t.expect(viewControl.exists).ok();
});

// installShareStubs records file handoffs and can delay or fail fetches made by Share.
const installShareStubs = ClientFunction(({ support = "yes", outcomes = [], delay = 0, status = 200, passthrough = false, hold = false } = {}) => {
  const calls = [];
  const requests = [];
  let release;
  const gate = hold ? new Promise((resolve) => {
    release = resolve;
  }) : Promise.resolve();
  let previousFile;
  window.viewerShareTest = { calls, requests, release };
  Object.defineProperty(navigator, "canShare", {
    configurable: true,
    value: support === "missing" ? undefined : ({ files }) => support === "yes" && files.length === 1 && files[0] instanceof File,
  });
  Object.defineProperty(navigator, "share", {
    configurable: true,
    value: ({ files }) => {
      const file = files[0];
      calls.push({ count: files.length, name: file.name, type: file.type, size: file.size, sameFile: file === previousFile });
      previousFile = file;
      const outcome = outcomes[calls.length - 1];
      if (outcome) {
        return Promise.reject(new DOMException(outcome, outcome));
      }
      return Promise.resolve();
    },
  });
  const fetch = window.fetch.bind(window);
  window.fetch = (input, options) => {
    const path = new URL(input, location.href).pathname;
    if (!/\/(t\/[^/]+\/[^/]+\/fit_(1920|1280|720)|videos\/[^/]+\/[^/]+\/avc)$/.test(path)) {
      return fetch(input, options);
    }
    requests.push(path);
    if (passthrough) {
      return fetch(input, options);
    }
    const type = path.endsWith("/avc") ? "video/mp4" : "image/jpeg";
    const hash = path.split("/").at(-3);
    const timer = new Promise((resolve) => setTimeout(resolve, delay));
    return Promise.all([timer, gate]).then(() => new Response(hash, { status, headers: { "content-type": type } }));
  };
  window.viewerShareTest.readFile = () => previousFile?.text();
  return window.isSecureContext;
});

// shareCalls reports the file list received by the navigator stub.
const shareCalls = ClientFunction(() => window.viewerShareTest.calls);
// shareCallCount allows TestCafe to wait for an asynchronous handoff.
const shareCallCount = ClientFunction(() => window.viewerShareTest.calls.length);
// firstMediaRequest returns the first request for a preloaded rendition.
const firstMediaRequest = ClientFunction(() => window.viewerShareTest.requests[0]);
// mediaRequests reports Share's fetches separately from the viewer's display and playback.
const mediaRequests = ClientFunction(() => window.viewerShareTest.requests);
// sharedBody reads the current handoff for assertions about slide identity.
const sharedBody = ClientFunction(() => window.viewerShareTest.readFile());
// releaseMedia lets a delayed fixture response finish once the busy state was observed.
const releaseMedia = ClientFunction(() => window.viewerShareTest.release());
// setCachedLimit simulates the client config returned by a lower-limit server.
const setCachedLimit = ClientFunction((limit) => {
  document.querySelector("#app").__vue_app__.config.globalProperties.$config.values.thumbPrecacheLimit = limit;
});
// saveDownloadSetting changes the actual setting through the running app.
const saveDownloadSetting = ClientFunction((enabled) => {
  const app = document.querySelector("#app").__vue_app__.config.globalProperties;
  return app.$api.post("settings", { features: { download: enabled } }).then((response) => response.status);
});
// preferredHevcFormat checks the application's actual playback format selection.
const preferredHevcFormat = ClientFunction(() => document.querySelector("#app").__vue_app__.config.globalProperties.$util.videoFormat("hvc1", "video/mp4"));

// Set playback support before PhotoPrism evaluates its browser capability flags.
const hevcSupport = { content: `
  const canPlayType = HTMLMediaElement.prototype.canPlayType;
  HTMLMediaElement.prototype.canPlayType = function (type) {
    return /hvc1|hev1/.test(type) ? "probably" : canPlayType.call(this, type);
  };
` };

// showCards selects the cards view, which small screens offer in the View menu.
async function showCards(t) {
  if (!(await toolbar.cardsViewAction.visible)) {
    await t.click(Selector("button.action-view"));
  }
  await t.click(Selector(".action-view-cards"));
}

// openFixtureViewer uses real browser navigation and substitutes known media rows before opening the Lightbox.
async function openFixtureViewer(t, fixtures) {
  await showCards(t);
  await toolbar.search("type:image");
  const results = [];
  for (const [index, [name, type, duration]] of fixtures.entries()) {
    const uid = await photo.getNthPhotoUid("image", index);
    const hash = String(index + 1).repeat(40);
    results.push({
      UID: uid, Hash: hash, PreviewHash: hash, OriginalName: name, Type: type, Title: name, Codec: type === "video" ? "hvc1" : "", Duration: duration || 0,
      Thumbs: { fit_720: { w: 720, h: 480, src: "/static/img/404.jpg" } },
    });
  }
  const hook = RequestMock().onRequestTo((request) => request.method === "get" && request.url.split("?")[0].endsWith("/api/v1/photos/view"))
    .respond(results, 200, { "content-type": "application/json", "x-count": String(results.length), "x-limit": "100" });
  await t.addRequestHooks(hook);
  await viewer.openPhotoViewer("uid", results[0].UID);
  return results;
}

// openMenu uses the viewer activator on both mobile and desktop layouts.
async function openMenu(t) {
  await t.hover(viewer.menuButton);
  if (!(await menu.visible)) {
    await t.click(viewer.menuButton);
  }
  await t.expect(menu.visible).ok();
}

// expectFile checks the File recorded by navigator.share.
async function expectFile(t, name, type, count = 1) {
  await t.expect(shareCallCount()).eql(count);
  const result = await shareCalls();
  await t.expect(result.at(-1).count).eql(1).expect(result.at(-1).name).eql(name).expect(result.at(-1).type).eql(type);
  await t.expect(result.at(-1).size).gt(0);
}

test.meta({ mode: "auth", type: "short", testID: "viewer-share-001" })("Common: Share a JPEG on a phone", async (t) => {
  await t.resizeWindow(390, 844);
  await page.login("admin", "photoprism");
  await t.expect(viewControl.exists).ok();
  await openFixtureViewer(t, [["beach.jpg", "image"]]);
  await t.expect(await installShareStubs()).ok();
  await openMenu(t);
  await t.expect(downloadItem.visible).ok();
  await t.expect(menu.find(".action-download + .action-share .mdi-export-variant").exists).ok();
  await t.expect(menu.find(".action-export + .action-share").exists).notOk();
  await t.expect(firstMediaRequest()).match(/\/fit_1920$/);
  await t.click(shareItem);
  await expectFile(t, "beach.jpg", "image/jpeg");
  await t.expect(confirmDialog.visible).notOk();
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-002" })("Common: Share a JPEG on desktop", async (t) => {
  await t.resizeWindow(1280, 800).navigateTo(browse);
  await t.expect(await installShareStubs()).ok();
  await openFixtureViewer(t, [["beach.jpg", "image"]]);
  await openMenu(t);
  await t.click(shareItem);
  await expectFile(t, "beach.jpg", "image/jpeg");
});

const mediaCases = [
  ["RAW", "IMG_0001.CR3", "raw", "IMG_0001.jpg", "image/jpeg"],
  ["HEIC", "IMG_0002.heic", "image", "IMG_0002.jpg", "image/jpeg"],
  ["PNG", "diagram.png", "image", "diagram.jpg", "image/jpeg"],
  ["Apple Live Photo", "IMG_0003.heic", "live", "IMG_0003.jpg", "image/jpeg"],
  ["GIF", "cat.gif", "animated", "cat.mp4", "video/mp4"],
  ["Animated WebP", "loop.webp", "animated", "loop.mp4", "video/mp4"],
];

for (const [index, [label, original, type, name, mime]] of mediaCases.entries()) {
  test.meta({ mode: "public", type: "short", testID: `viewer-share-media-${index + 1}` })(`Common: Share a ${label} rendition`, async (t) => {
    await t.navigateTo(browse);
    await t.expect(await installShareStubs()).ok();
    await openFixtureViewer(t, [[original, type, 3e9]]);
    await openMenu(t);
    await t.click(shareItem);
    await expectFile(t, name, mime);
    const requests = await mediaRequests();
    await t.expect(requests.length).eql(1);
    await t.expect(requests[0]).match(mime === "video/mp4" ? /\/api\/v1\/videos\/[^/]+\/[^/]+\/avc$/ : /\/t\/[^/]+\/[^/]+\/fit_1920$/);
  });
}

test.meta({ mode: "public", type: "short", testID: "viewer-share-003" }).clientScripts(hevcSupport)("Common: Share AVC video on demand and confirm after activation expires", async (t) => {
  await t.resizeWindow(390, 844).navigateTo(browse);
  await t.expect(await installShareStubs({ outcomes: ["NotAllowedError"], delay: 3000 })).ok();
  await openFixtureViewer(t, [["holiday.mov", "video", 20e9]]);
  await t.expect(preferredHevcFormat()).eql("hvc");
  await openMenu(t);
  await t.expect(shareItem.visible).ok();
  await t.expect(mediaRequests()).eql([]);
  await t.click(shareItem);
  await t.expect(progress.visible).ok();
  await t.expect(confirmDialog.visible).ok();
  await t.expect(progress.visible).notOk();
  await t.click(confirmDialog.find(".action-confirm"));
  await expectFile(t, "holiday.mp4", "video/mp4", 2);
  const calls = await shareCalls();
  await t.expect(calls[1].sameFile).ok();
  const requests = await mediaRequests();
  await t.expect(requests.length).eql(1);
  await t.expect(requests[0]).match(/\/api\/v1\/videos\/[^/]+\/[^/]+\/avc$/);
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-004" })("Common: Cancel the share sheet or activation confirmation", async (t) => {
  await t.navigateTo(browse);
  await t.expect(await installShareStubs({ outcomes: ["AbortError", "NotAllowedError"] })).ok();
  await openFixtureViewer(t, [["beach.jpg", "image"]]);
  await openMenu(t);
  await t.click(shareItem);
  await expectFile(t, "beach.jpg", "image/jpeg");
  await t.expect(error.visible).notOk();
  await t.expect(lightbox.visible).ok();
  await openMenu(t);
  await t.click(shareItem);
  await t.expect(confirmDialog.visible).ok();
  await t.click(confirmDialog.find(".action-cancel"));
  await t.expect(confirmDialog.visible).notOk();
  await t.expect(error.visible).notOk();
  await t.expect(lightbox.visible).ok();
  await expectFile(t, "beach.jpg", "image/jpeg", 2);
});

for (const support of ["missing", "no"]) {
  test.meta({ mode: "public", type: "short", testID: `viewer-share-api-${support}` })(`Common: Hide Share when file sharing is ${support === "missing" ? "unavailable" : "refused"}`, async (t) => {
    await t.navigateTo(browse);
    await t.expect(await installShareStubs({ support })).ok();
    await openFixtureViewer(t, [["beach.jpg", "image"]]);
    await openMenu(t);
    await t.expect(downloadItem.visible).ok();
    await t.expect(shareItem.exists).notOk();
    await t.expect(mediaRequests()).eql([]);
  });
}

for (const type of ["image", "video"]) {
  test.meta({ mode: "public", type: "short", testID: `viewer-share-error-${type}` })(`Common: A failed ${type} share leaves the viewer usable`, async (t) => {
    await t.navigateTo(browse);
    await t.expect(await installShareStubs({ status: 500 })).ok();
    const [first, second] = await openFixtureViewer(t, [[type === "video" ? "holiday.mov" : "beach.jpg", type], ["next.jpg", "image"]]);
    await openMenu(t);
    await t.click(shareItem);
    await t.expect(error.visible).ok();
    await t.expect(shareCalls()).eql([]);
    await t.expect(lightbox.visible).ok();
    await t.pressKey("right");
    await t.expect(lightbox.find('img[alt="' + second.Title + '"]').with({ visibilityCheck: true }).visible).ok();
    await t.expect(first.UID).notEql(second.UID);
  });
}

test.meta({ mode: "public", type: "short", testID: "viewer-share-005" })("Common: Share the current JPEG at the lower cached limit", async (t) => {
  await t.resizeWindow(1280, 800).navigateTo(browse);
  await t.expect(await installShareStubs({ delay: 2000, hold: true })).ok();
  await setCachedLimit(1280);
  const results = await openFixtureViewer(t, [["a.jpg", "image"], ["b.jpg", "image"]]);
  await openMenu(t);
  await t.expect(shareItem.visible).ok();
  await t.expect(firstMediaRequest()).match(/1{40}\/[^/]+\/fit_1280$/);
  await t.click(lightbox.find(".pswp__button--arrow--next"));
  await t.expect(lightbox.find(".pswp__dynamic-caption").withText("b.jpg").visible).ok();
  await openMenu(t);
  await t.click(shareItem);
  await t.expect(progress.visible).ok();
  await openMenu(t);
  await t.expect(shareItem.hasClass("v-list-item--disabled")).ok();
  await releaseMedia();
  await expectFile(t, "b.jpg", "image/jpeg");
  await t.expect(sharedBody()).eql(results[1].Hash);
});

test.meta({ mode: "auth", type: "short", testID: "viewer-share-006" })("Common: Share from an album link only when downloads are enabled", async (t) => {
  await t.resizeWindow(1280, 800).navigateTo(shareLink);
  await t.expect(toolbar.toolbarSecondTitle.withText("British Columbia").visible).ok();
  await viewer.openPhotoViewer("nth", 0);
  await t.expect(await installShareStubs({ passthrough: true })).ok();
  await openMenu(t);
  await t.expect(downloadItem.visible).ok();
  await t.click(shareItem);
  await t.expect(shareCallCount()).eql(1);
  const calls = await shareCalls();
  await t.expect(calls[0].type).eql("image/jpeg");
  await t.expect(calls[0].name).match(/\.jpg$/);
  await t.expect(calls[0].size).gt(0);
  await t.useRole(admin);
  await t.navigateTo(browse);
  await t.expect(viewControl.exists).ok();
  await t.expect(await saveDownloadSetting(false)).eql(200);
  try {
    await t.navigateTo(browse);
    await t.expect(await installShareStubs()).ok();
    await viewer.openPhotoViewer("nth", 0);
    await openMenu(t);
    await t.expect(downloadItem.exists).notOk();
    await t.expect(shareItem.exists).notOk();
    await t.useRole(Role.anonymous());
    await t.navigateTo(shareLink);
    await t.expect(toolbar.toolbarSecondTitle.withText("British Columbia").visible).ok();
    await viewer.openPhotoViewer("nth", 0);
    await t.expect(await installShareStubs()).ok();
    await openMenu(t);
    await t.expect(downloadItem.exists).notOk();
    await t.expect(shareItem.exists).notOk();
  } finally {
    await t.useRole(admin);
    await t.navigateTo(browse);
    await t.expect(viewControl.exists).ok();
    await t.expect(await saveDownloadSetting(true)).eql(200);
  }
});
