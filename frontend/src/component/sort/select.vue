<template>
  <div class="p-sort-select">
    <v-menu v-model="menuOpen" :disabled="disabled" :close-on-content-click="false" location="bottom start" class="action-menu" content-class="p-sort-select__menu">
      <template #activator="{ props: menuProps }">
        <!-- A read-only field shows the option and opens the menu, like the button of the toolbar sort menu. -->
        <v-text-field
          v-bind="menuProps"
          :model-value="selectedText"
          :label="label"
          :aria-label="fieldLabel"
          :disabled="disabled"
          readonly
          role="button"
          hide-details
          class="p-sort-select__field"
          @keydown.enter.space.prevent="openMenu"
        >
          <template #append-inner>
            <v-icon icon="mdi-menu-down" aria-hidden="true"></v-icon>
          </template>
          <template #append>
            <v-btn
              ref="direction"
              :icon="arrowIcon"
              :aria-label="directionLabel"
              :title="directionLabel"
              :data-direction="reversed ? 'reversed' : 'default'"
              :disabled="disabled || !directional"
              variant="plain"
              density="comfortable"
              class="action-sort-direction"
              @mousedown.stop
              @keydown.enter.space.down.up.stop
              @click.stop="toggleDirection"
            ></v-btn>
          </template>
        </v-text-field>
      </template>
      <p-sort-list :options="items" :model-value="modelValue" @choose="chooseRow"></p-sort-list>
    </v-menu>
  </div>
</template>
<script>
import { canonicalOrder, formatOrder, naturalSuffix, orderKey, photoOptions, sortArrowIcon, sortLabel, sortReversed } from "common/sort";
import PSortList from "component/sort/list.vue";

// PSortSelect picks a sort option and its direction in forms, with one order string such as "newest-desc" as v-model.
export default {
  name: "PSortSelect",
  components: { PSortList },
  props: {
    modelValue: { type: String, default: "" },
    options: { type: Array, required: true },
    label: { type: String, default: "" },
    disabled: { type: Boolean, default: false },
  },
  emits: ["update:modelValue"],
  // data tracks the menu and which control should get focus back once the form is enabled again.
  data() {
    return { menuOpen: false, restoreFocus: "" };
  },
  computed: {
    // key returns the option key of the current order.
    key() {
      return orderKey(this.modelValue);
    },
    // items lists the options, plus the current key if it is not one of them, so a stored value stays visible.
    items() {
      if (!this.key || this.options.some((item) => item.value === this.key)) {
        return this.options;
      }
      const known = [...photoOptions("browse"), ...photoOptions("archive")].find((item) => item.value === this.key);
      return [...this.options, known || { value: this.key, text: this.key }];
    },
    // selectedText returns the name of the current option.
    selectedText() {
      return this.items.find((item) => item.value === this.key)?.text || this.key;
    },
    // fieldLabel names the field with its current option and direction for assistive technology.
    fieldLabel() {
      const arrow = this.directional ? (this.reversed ? " \u2191" : " \u2193") : "";
      return `${this.label ? this.label + ": " : ""}${this.selectedText}${arrow}`;
    },
    // reversed reports whether the current order is the reverse of what its option describes.
    reversed() {
      return sortReversed(this.modelValue);
    },
    // directional reports whether the current option can be reversed.
    directional() {
      return !!naturalSuffix(this.key);
    },
    // arrowIcon points down for the order the option describes and up for its reverse, as in the sort menu.
    arrowIcon() {
      return sortArrowIcon(this.reversed);
    },
    // directionLabel describes the order that pressing the direction button selects.
    directionLabel() {
      const item = this.items.find((entry) => entry.value === this.key);
      return sortLabel(formatOrder(this.key, !this.reversed), item);
    },
  },
  watch: {
    // disabled returns focus to the control that made the change after a form disabled it while saving.
    disabled(value) {
      if (!value && this.restoreFocus) {
        const target = this.restoreFocus;
        this.restoreFocus = "";
        this.$nextTick(() => {
          if (document.activeElement === document.body) {
            this.focusControl(target);
          }
        });
      }
    },
  },
  methods: {
    // openMenu opens the options with the keyboard, as a click on the field does.
    openMenu() {
      if (!this.disabled) {
        this.menuOpen = true;
      }
    },
    // focusControl focuses the field ("field") or the direction button ("direction").
    focusControl(target) {
      if (target === "direction") {
        this.$refs.direction?.$el?.focus();
      } else {
        this.$el?.querySelector?.(".p-sort-select__field input")?.focus();
      }
    },
    // chooseRow applies a menu row: its name selects the order it describes, an arrow the given direction.
    chooseRow(item, reversed) {
      this.menuOpen = false;
      if (!this.disabled) {
        this.emitOrder(formatOrder(item.value, !!reversed), "field");
      }
    },
    // toggleDirection switches the current option to its other direction.
    toggleDirection() {
      if (!this.disabled && this.directional) {
        this.emitOrder(formatOrder(this.key, !this.reversed), "direction");
      }
    },
    // emitOrder emits an order string that differs from the current one in more than its spelling,
    // and remembers which control gets focus back if the form disables its fields while saving it.
    emitOrder(value, control) {
      if (value === canonicalOrder(this.modelValue)) {
        return;
      }
      this.restoreFocus = control || "";
      this.$emit("update:modelValue", value);
      this.$nextTick(() => {
        if (!this.disabled) {
          this.restoreFocus = "";
        }
      });
    },
  },
};
</script>
