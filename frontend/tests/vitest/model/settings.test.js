import { describe, it, expect, vi, onTestFinished } from "vitest";
import "../fixtures";
import $api from "common/api";
import Settings from "model/settings";

describe("model/settings", () => {
  it("should return if key was changed", () => {
    const model = new Settings({ ui: { language: "de", scrollbar: false } });
    expect(model.changed("ui", "scrollbar")).toBe(false);
    expect(model.changed("ui", "language")).toBe(false);
  });

  it("should load settings", async () => {
    const model = new Settings({ ui: { language: "de", scrollbar: false } });
    const response = await model.load();
    expect(response["ui"]["scrollbar"]).toBe(false);
    expect(response["ui"]["language"]).toBe("de");
  });

  it("shows a saved videos start page as media and stores it with the next change to a UI setting", async () => {
    const post = vi.spyOn($api, "post").mockResolvedValueOnce({ data: { ui: { language: "de", startPage: "videos" }, index: { path: "/" } } });
    onTestFinished(() => post.mockRestore());

    const model = new Settings({ ui: { language: "de", startPage: "videos" }, index: { path: "/" } });
    expect(model.ui.startPage).toBe("media");
    expect(model.getValues(true)).toEqual({});

    // Other settings are saved without the ui object, also after the response of a save.
    model.index.path = "/a";
    await model.save();
    expect(post.mock.calls[0][1].ui).toBeUndefined();
    expect(model.index.path).toBe("/");
    expect(model.ui.startPage).toBe("media");
    model.index.path = "/b";
    expect(model.getValues(true).ui).toBeUndefined();

    model.ui.language = "en";
    expect(model.getValues(true).ui).toEqual({ language: "en", startPage: "media" });
  });

  it("keeps other start pages unchanged", () => {
    const model = new Settings({ ui: { language: "de", startPage: "albums" } });
    expect(model.ui.startPage).toBe("albums");
    expect(model.getValues(true)).toEqual({});
  });

  it("should save settings", async () => {
    const model = new Settings({ ui: { language: "de", scrollbar: false } });
    const response = await model.save();
    expect(response["ui"]["scrollbar"]).toBe(false);
    expect(response["ui"]["language"]).toBe("de");
  });
});
