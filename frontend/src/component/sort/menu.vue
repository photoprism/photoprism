<template>
  <v-menu ref="menu" v-model="open" :open-on-hover="openOnHover" :close-on-content-click="false" location="bottom end" class="action-menu">
    <template #activator="{ props }">
      <!-- Stops mousedown and keyup, so a surrounding search field neither takes focus nor handles the key. -->
      <v-btn
        v-bind="props"
        :aria-label="label"
        :title="label"
        :disabled="disabled"
        rounded="pill"
        variant="plain"
        class="action-sort width-auto px-1"
        @mousedown.stop
        @keyup.stop
      >
        <v-icon icon="mdi-sort-variant"></v-icon>
        <v-icon v-if="active && directional" :icon="arrowIcon(active.value, isReversed)" size="small"></v-icon>
      </v-btn>
    </template>
    <p-sort-list :options="options" :model-value="modelValue" :list-class="listClass" @choose="choose"></p-sort-list>
  </v-menu>
</template>
<script>
import { canonicalOrder, naturalSuffix, orderKey, selectSort, sortArrowIcon, sortLabel, sortReversed } from "common/sort";
import { inertWhenClosed } from "common/menu";
import PSortList from "component/sort/list.vue";

export default {
  name: "PSortMenu",
  components: { PSortList },
  props: {
    options: { type: Array, required: true },
    modelValue: { type: String, required: true },
    listClass: { type: String, default: "" },
    disabled: { type: Boolean, default: false },
  },
  emits: ["update:modelValue"],
  // data initializes the menu visibility.
  data() {
    return { open: false, restoreFocus: false };
  },
  computed: {
    // openOnHover reflects the current accessibility preference.
    openOnHover() {
      return this.$util.shouldOpenOnHover();
    },
    // active returns the currently selected menu entry.
    active() {
      return this.options.find((item) => this.isActive(item));
    },
    // directional reports whether the active option has a direction.
    directional() {
      return !!naturalSuffix(this.active?.value);
    },
    // isReversed reports whether the current sort is reversed.
    isReversed() {
      return sortReversed(this.modelValue);
    },
    // label describes the current sort for tooltips and assistive technology.
    label() {
      return sortLabel(this.modelValue, this.active);
    },
  },
  watch: {
    // open makes the closed menu inert, so a pointer resting over it cannot open it again.
    open(value) {
      inertWhenClosed(this.$refs.menu, value);
    },
    // disabled restores keyboard focus after the selected sort finishes loading.
    disabled(value) {
      if (!value && this.restoreFocus) {
        this.$nextTick(this.focusButton);
      }
    },
  },
  methods: {
    // focusButton returns focus unless the user has moved to another control.
    focusButton(complete = true) {
      const active = document.activeElement;
      if (active === document.body || active?.classList.contains("p-page")) {
        this.$refs.menu?.activatorEl?.focus();
      }
      if (complete) {
        this.restoreFocus = false;
      }
    },
    arrowIcon: sortArrowIcon,
    // isActive matches a menu entry by the key of the current order, including legacy aliases.
    isActive(item) {
      return orderKey(this.modelValue) === item.value;
    },
    // choose closes the menu and emits only a changed sort selection.
    choose(item, reversed) {
      if (this.disabled) {
        return;
      }
      const next = selectSort(this.modelValue, item, reversed);
      this.open = false;
      if (next !== canonicalOrder(this.modelValue)) {
        this.restoreFocus = true;
        this.$emit("update:modelValue", next);
        this.$nextTick(() => {
          if (!this.disabled) {
            this.focusButton(false);
          }
        });
      }
    },
  },
};
</script>
