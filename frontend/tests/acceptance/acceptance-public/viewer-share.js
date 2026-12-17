import testcafeconfig from "../../testcafeconfig.json";
import PhotoViewer from "../page-model/photoviewer";
import Places from "../page-model/places";
import {
  controlShareFetch, expectSharedFile, releaseShareFetch, setShareOutcomes,
  shareCallCount, shareCalls, shareClientScript, shareRequestPaths, shareWindowSize,
} from "../page-model/share";

fixture`Test share from the photo viewer`.page`${testcafeconfig.url}`
  .beforeEach(async (t) => {
    t.ctx.windowSize = await shareWindowSize();
  })
  .afterEach(async (t) => {
    await t.resizeWindow(...t.ctx.windowSize);
  });

const viewer = new PhotoViewer();
const places = new Places();

test.meta("testID", "viewer-share-001").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share a JPEG on a phone", async (t) => {
  await t.resizeWindow(390, 844);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("download", true);
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await t.expect(viewer.shareAfterDownloadIcon.exists).ok();
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("elephantRAW.jpg", "image/jpeg");
  await t.expect(viewer.shareConfirmDialog.exists).notOk();
});

test.meta("testID", "viewer-share-002").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share a JPEG rendition of RAW on desktop", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("elephantRAW.jpg", "image/jpeg");
});

test.meta("testID", "viewer-share-003").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share a video once while preparing and reuse it on confirmation", async (t) => {
  await t.resizeWindow(390, 844);
  await viewer.openPhotoViewerForSearch("name:Gopher");
  await controlShareFetch({ video: true });
  await setShareOutcomes("NotAllowedError");
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareProgress.visible).ok();
  await viewer.openActionMenu();
  await t.expect(viewer.shareItem.hasClass("v-list-item--disabled")).ok();
  await t.dispatchEvent(viewer.shareItem, "click");
  await t.expect(shareCallCount()).eql(0);
  await releaseShareFetch();
  await t.expect(viewer.shareConfirmDialog.withText("Share now?").visible).ok();
  await t.expect(viewer.shareProgress.exists).notOk();
  await expectSharedFile("Gopher.mp4", "video/mp4");
  await t.click(viewer.shareConfirm);
  await expectSharedFile("Gopher.mp4", "video/mp4", 2);
  await t.expect((await shareCalls())[1].sameFile).ok();
  await t.expect((await shareRequestPaths()).length).eql(1);
});

test.meta("testID", "viewer-share-004").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Dismiss the share sheet or cancel confirmation", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await setShareOutcomes("AbortError", "NotAllowedError");
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("elephantRAW.jpg", "image/jpeg");
  await t.expect(viewer.shareError.exists).notOk();
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareConfirmDialog.withText("Share now?").visible).ok();
  await t.click(viewer.shareCancel);
  await t.expect(viewer.shareConfirmDialog.exists).notOk().expect(viewer.shareError.exists).notOk().expect(viewer.viewer.visible).ok();
  await expectSharedFile("elephantRAW.jpg", "image/jpeg", 2);
});

test.meta("testID", "viewer-share-005").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share the current JPEG after changing slides", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW|albums-002_3");
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await t.expect(shareRequestPaths()).notEql([]);
  await t.click(viewer.nextButton);
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("albums-002_3.jpg", "image/jpeg");
});

test.meta("testID", "viewer-share-007").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share a JPEG rendition of PNG", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Shot_1", { path: "/library/all" });
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("Shot_1.jpg", "image/jpeg");
});

test.meta("testID", "viewer-share-008").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share an indexed AVC MP4", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Gopher");
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await t.expect(shareRequestPaths()).eql([]);
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("Gopher.mp4", "video/mp4");
  await t.expect((await shareRequestPaths()).length).eql(1);
});

test.meta("testID", "viewer-share-009").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Keep the current slide while Share confirmation is open", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Shot_1|elephantRAW|albums-002_3", { path: "/library/all", index: 1 });
  await t.expect(viewer.dynamicCaption.withText("ElephantRAW / 2018").visible).ok();
  await setShareOutcomes("NotAllowedError");
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareConfirmDialog.withText("Share now?").visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.dynamicCaption.withText("ElephantRAW / 2018").visible).ok();
  await t.pressKey("left");
  await t.expect(viewer.dynamicCaption.withText("ElephantRAW / 2018").visible).ok();
  await t.pressKey("esc");
  await t.expect(viewer.shareConfirmDialog.exists).notOk().expect(viewer.viewer.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
});

test.meta("testID", "viewer-share-010").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript("missing"))("Common: Hide Share when file sharing is unavailable", async (t) => {
  await t.resizeWindow(390, 844);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("download", true);
  await viewer.checkPhotoViewerActionAvailability("share", false);
  await t.expect(shareRequestPaths()).eql([]);
});

test.meta("testID", "viewer-share-011").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript("no"))("Common: Hide Share when file sharing is refused", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("download", true);
  await viewer.checkPhotoViewerActionAvailability("share", false);
  await t.expect(shareRequestPaths()).eql([]);
});

test.meta("testID", "viewer-share-012").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: A failed JPEG share leaves the viewer usable", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW|albums-002_3");
  await controlShareFetch({ fail: true });
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareError.withText("Something went wrong, try again").visible).ok().expect(shareCallCount()).eql(0).expect(viewer.viewer.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.slideImage.withAttribute("alt", "Albums / 2015").filterVisible().exists).ok();
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
});

test.meta("testID", "viewer-share-013").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: A failed video share leaves the viewer usable", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Gopher|albums-002_3");
  await controlShareFetch({ video: true, fail: true });
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareError.withText("Something went wrong, try again").visible).ok().expect(shareCallCount()).eql(0).expect(viewer.viewer.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.slideImage.withAttribute("alt", "Albums / 2015").filterVisible().exists).ok();
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
});

test.meta("testID", "viewer-share-014").meta({ type: "short", mode: "public" }).clientScripts(shareClientScript())("Common: Share a JPEG from Places", async (t) => {
  await t.resizeWindow(1280, 800).navigateTo("/library/places");
  await places.search("name:IMG_4557");
  await t.click(places.photoMarker.withAttribute("title", "Cape / Bowen Island / 2019"));
  await t.expect(viewer.viewer.visible).ok();
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("IMG_4557.jpg", "image/jpeg");
});
