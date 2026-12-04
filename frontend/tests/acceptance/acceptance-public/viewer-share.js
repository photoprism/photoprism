import { RequestLogger } from "testcafe";
import testcafeconfig from "../../testcafeconfig.json";
import PhotoViewer from "../page-model/photoviewer";
import Places from "../page-model/places";
import {
  controlShareFetch, expectSharedFile, releaseShareFetch, setShareOutcomes,
  shareCallCount, shareCalls, shareClientScript, shareRequestPaths,
} from "../page-model/share";

fixture`Test share from the photo viewer`.page`${testcafeconfig.url}`;

const viewer = new PhotoViewer();
const places = new Places();

// JPEG names follow Settings > Download > File Name and include the thumbnail size suffix.
// Vitest covers the unsuffixed indexed-name fallback when the attachment name is unavailable.

test.meta({ mode: "public", type: "short", testID: "viewer-share-002" }).clientScripts(shareClientScript())("Common: Share a JPEG rendition of RAW on desktop", async (t) => {
  const viewerResponses = RequestLogger(/\/api\/v1\/photos\/view\?/, { logResponseBody: true, stringifyResponseBody: true });
  await t.resizeWindow(1280, 800).addRequestHooks(viewerResponses);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await t.expect(viewerResponses.contains(({ response }) => response.statusCode === 200 && JSON.parse(response.body)[0]?.OriginalName === "elephantRAW.CR2")).ok("The viewer response must include OriginalName elephantRAW.CR2");
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("elephantRAW_fit_1920.jpg", "image/jpeg");
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-png" }).clientScripts(shareClientScript())("Common: Share a JPEG rendition of PNG", async (t) => {
  const viewerResponses = RequestLogger(/\/api\/v1\/photos\/view\?/, { logResponseBody: true, stringifyResponseBody: true });
  await t.resizeWindow(1280, 800).addRequestHooks(viewerResponses);
  await viewer.openPhotoViewerForSearch("name:Shot_1", { path: "/library/all" });
  await t.expect(viewerResponses.contains(({ response }) => response.statusCode === 200 && JSON.parse(response.body)[0]?.OriginalName === "Shot_1.png")).ok("The viewer response must include OriginalName Shot_1.png");
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("Shot_1_fit_1920.jpg", "image/jpeg");
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-video" }).clientScripts(shareClientScript())("Common: Share an AVC rendition of a video", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Gopher");
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await t.expect(shareRequestPaths()).eql([]);
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("Gopher.mp4", "video/mp4");
  await t.expect(shareRequestPaths()).eql(["/api/v1/videos/760db00794f696795f79b09857d220ec7d62a519/public/avc"]);
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-003" }).clientScripts(shareClientScript())("Common: Share a video once while preparing and reuse it on confirmation", async (t) => {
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
  await t.expect(viewer.shareConfirmDialog.visible).ok();
  await t.expect(viewer.shareProgress.exists).notOk();
  await expectSharedFile("Gopher.mp4", "video/mp4");
  await t.click(viewer.shareConfirm);
  await expectSharedFile("Gopher.mp4", "video/mp4", 2);
  await t.expect((await shareCalls())[1].sameFile).ok();
  await t.expect(shareRequestPaths()).eql(["/api/v1/videos/760db00794f696795f79b09857d220ec7d62a519/public/avc"]);
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-004" }).clientScripts(shareClientScript())("Common: Dismiss the share sheet or cancel confirmation", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await setShareOutcomes("AbortError", "NotAllowedError");
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("elephantRAW_fit_1920.jpg", "image/jpeg");
  await t.expect(viewer.shareError.exists).notOk();
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareConfirmDialog.visible).ok();
  await t.click(viewer.shareCancel);
  await t.expect(viewer.shareConfirmDialog.exists).notOk().expect(viewer.shareError.exists).notOk().expect(viewer.viewer.visible).ok();
  await expectSharedFile("elephantRAW_fit_1920.jpg", "image/jpeg", 2);
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-keyboard" }).clientScripts(shareClientScript())("Common: Keep the current slide while Share confirmation is open", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Shot_1|elephantRAW|albums-002_3", { path: "/library/all", index: 1 });
  await t.expect(viewer.dynamicCaption.withText("ElephantRAW / 2018").visible).ok();
  await setShareOutcomes("NotAllowedError");
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareConfirmDialog.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.dynamicCaption.withText("ElephantRAW / 2018").visible).ok();
  await t.pressKey("left");
  await t.expect(viewer.dynamicCaption.withText("ElephantRAW / 2018").visible).ok();
  await t.pressKey("esc");
  await t.expect(viewer.shareConfirmDialog.exists).notOk().expect(viewer.viewer.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-005" }).clientScripts(shareClientScript())("Common: Share the current JPEG after changing slides", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW|albums-002_3");
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await t.expect(shareRequestPaths()).eql(["/api/v1/t/a93fb117d18ceade8b0299e0d9b5e6bf69c4cd6b/public/fit_1920"]);
  await t.click(viewer.nextButton);
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("albums-002_3_fit_1920.jpg", "image/jpeg");
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-api-missing" }).clientScripts(shareClientScript("missing"))("Common: Hide Share when file sharing is unavailable", async (t) => {
  await t.resizeWindow(390, 844);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("download", true);
  await viewer.checkPhotoViewerActionAvailability("share", false);
  await t.expect(shareRequestPaths()).eql([]);
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-api-no" }).clientScripts(shareClientScript("no"))("Common: Hide Share when file sharing is refused", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("download", true);
  await viewer.checkPhotoViewerActionAvailability("share", false);
  await t.expect(shareRequestPaths()).eql([]);
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-error-image" }).clientScripts(shareClientScript())("Common: A failed JPEG share leaves the viewer usable", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:elephantRAW|albums-002_3");
  await controlShareFetch({ fail: true });
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareError.visible).ok().expect(shareCallCount()).eql(0).expect(viewer.viewer.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.slideImage.withAttribute("alt", "Albums / 2015").filterVisible().exists).ok();
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-error-video" }).clientScripts(shareClientScript())("Common: A failed video share leaves the viewer usable", async (t) => {
  await t.resizeWindow(1280, 800);
  await viewer.openPhotoViewerForSearch("name:Gopher|albums-002_3");
  await controlShareFetch({ video: true, fail: true });
  await viewer.triggerPhotoViewerAction("share");
  await t.expect(viewer.shareError.visible).ok().expect(shareCallCount()).eql(0).expect(viewer.viewer.visible).ok();
  await t.pressKey("right");
  await t.expect(viewer.slideImage.withAttribute("alt", "Albums / 2015").filterVisible().exists).ok();
  await t.expect(viewer.dynamicCaption.withText("Albums / 2015").visible).ok();
});

test.meta({ mode: "public", type: "short", testID: "viewer-share-places" }).clientScripts(shareClientScript())("Common: Share a JPEG from Places", async (t) => {
  await t.resizeWindow(1280, 800).navigateTo("/library/places");
  await places.search("name:IMG_4557");
  await t.click(places.photoMarker.withAttribute("title", "Cape / Bowen Island / 2019"));
  await t.expect(viewer.viewer.visible).ok();
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("IMG_4557_fit_1920.jpg", "image/jpeg");
});
