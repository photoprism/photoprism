import { Selector } from "testcafe";

export default class Page {
  constructor() {
    this.dialogCancel = Selector(".action-cancel", { timeout: 15000 });
    this.dialogSave = Selector(".action-confirm", { timeout: 15000 });
    this.title = Selector(".input-title input", { timeout: 15000 });
    this.description = Selector(".input-description textarea", { timeout: 15000 });
    this.category = Selector(".input-category input:not([type='hidden'])", { timeout: 15000 });
    this.location = Selector(".input-location input", { timeout: 15000 });
    this.sortOrderSelect = Selector(".form-album-edit .input-order .v-input__control", { timeout: 15000 });
    this.sortOrderValue = Selector(".form-album-edit .input-order input", { timeout: 15000 });
    this.sortOrderDirection = Selector(".form-album-edit .input-order button.action-sort-direction", { timeout: 15000 });
  }
}
