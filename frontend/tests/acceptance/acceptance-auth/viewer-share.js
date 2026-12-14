import testcafeconfig from "../../testcafeconfig.json";
import Page from "../page-model/page";
import PhotoViewer from "../page-model/photoviewer";
import Toolbar from "../page-model/toolbar";
import { expectSharedFile, shareClientScript, shareWindowSize } from "../page-model/share";

fixture`Test authenticated share from the photo viewer`.page`${testcafeconfig.url}`
  .beforeEach(async (t) => {
    t.ctx.windowSize = await shareWindowSize();
  })
  .afterEach(async (t) => {
    await t.resizeWindow(...t.ctx.windowSize);
  });

const page = new Page();
const viewer = new PhotoViewer();
const toolbar = new Toolbar();

test.meta("testID", "viewer-share-001").meta({ type: "short", mode: "auth" }).clientScripts(shareClientScript())("Common: Share a JPEG on a phone", async (t) => {
  await t.resizeWindow(390, 844);
  await page.login("admin", "photoprism");
  await t.expect(toolbar.viewControl.exists).ok();
  await viewer.openPhotoViewerForSearch("name:elephantRAW");
  await viewer.checkPhotoViewerActionAvailability("download", true);
  await viewer.checkPhotoViewerActionAvailability("share", true);
  await t.expect(viewer.shareAfterDownloadIcon.exists).ok();
  await viewer.triggerPhotoViewerAction("share");
  await expectSharedFile("elephantRAW.jpg", "image/jpeg");
  await t.expect(viewer.shareConfirmDialog.exists).notOk();
});
