import { describe, it, expect } from "vitest";
import PPhotoViewCards from "component/photo/view/cards.vue";
import PPhotoViewMosaic from "component/photo/view/mosaic.vue";
import PPhotoViewList from "component/photo/view/list.vue";

describe("photo views sortedByEdited", () => {
  it.each([PPhotoViewCards, PPhotoViewMosaic, PPhotoViewList])("matches the edited order in both directions", (component) => {
    const sortedByEdited = (order) => component.computed.sortedByEdited.call({ filter: { order } });
    expect(sortedByEdited("edited")).toBe(true);
    expect(sortedByEdited("edited-desc")).toBe(true);
    expect(sortedByEdited("edited-asc")).toBe(true);
    expect(sortedByEdited("added-desc")).toBe(false);
    expect(sortedByEdited(undefined)).toBe(false);
  });
});
