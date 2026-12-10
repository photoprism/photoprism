<template>
  <v-select
    :model-value="key"
    :items="items"
    item-title="text"
    item-value="value"
    :label="label"
    :disabled="disabled"
    :menu-props="{ maxHeight: 346 }"
    hide-details
    class="p-sort-select"
    @update:model-value="chooseKey"
  >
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
        @keydown.enter.space.stop
        @click="toggleDirection"
      ></v-btn>
    </template>
  </v-select>
</template>
<script>
import { canonicalOrder, formatOrder, naturalSuffix, orderKey, photoOptions, sortLabel, sortReversed } from "common/sort";

// PSortSelect picks a sort option and its direction in forms, with one order string such as "newest-asc" as v-model.
export default {
  name: "PSortSelect",
  props: {
    modelValue: { type: String, default: "" },
    options: { type: Array, required: true },
    label: { type: String, default: "" },
    disabled: { type: Boolean, default: false },
  },
  emits: ["update:modelValue"],
  // data tracks whether the direction button should get focus back once the form is enabled again.
  data() {
    return { restoreFocus: false };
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
      return this.reversed ? "mdi-arrow-up" : "mdi-arrow-down";
    },
    // directionLabel describes the order that pressing the direction button selects.
    directionLabel() {
      const item = this.items.find((entry) => entry.value === this.key);
      return sortLabel(formatOrder(this.key, !this.reversed), item);
    },
  },
  watch: {
    // disabled returns focus to the direction button after a form disabled it while saving the change.
    disabled(value) {
      if (!value && this.restoreFocus) {
        this.restoreFocus = false;
        this.$nextTick(() => {
          if (document.activeElement === document.body) {
            this.$refs.direction?.$el?.focus();
          }
        });
      }
    },
  },
  methods: {
    // chooseKey selects an option in the order it describes.
    chooseKey(key) {
      this.emitOrder(formatOrder(key, false));
    },
    // toggleDirection switches the current option to its other direction.
    toggleDirection() {
      if (!this.disabled && this.directional) {
        this.restoreFocus = true;
        this.emitOrder(formatOrder(this.key, !this.reversed));
        // Only a form that disables its fields right away while saving needs the focus back.
        this.$nextTick(() => {
          if (!this.disabled) {
            this.restoreFocus = false;
          }
        });
      }
    },
    // emitOrder emits an order string that differs from the current one in more than its spelling.
    emitOrder(value) {
      if (value !== canonicalOrder(this.modelValue)) {
        this.$emit("update:modelValue", value);
      }
    },
  },
};
</script>
