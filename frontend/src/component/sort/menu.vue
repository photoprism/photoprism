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
        <v-icon v-if="active" :icon="arrowIcon(isReversed)" size="small"></v-icon>
      </v-btn>
    </template>
    <v-list
      role="group"
      :aria-label="$gettext('Sort Order')"
      bg-color="navigation"
      density="compact"
      slim
      nav
      class="action-menu__list p-sort-menu__list"
      :class="listClass"
    >
      <div
        v-for="item in options"
        :key="item.value"
        class="action-menu__row d-flex align-center rounded"
        :class="{ 'action-menu__row--active': isActive(item) }"
      >
        <v-list-item
          :title="item.text"
          :prepend-icon="item.icon"
          role="button"
          :aria-pressed="isActive(item)"
          :active="isActive(item)"
          :data-sort="item.value"
          color="primary"
          class="flex-grow-1"
          @click="choose(item)"
        ></v-list-item>
        <v-btn
          v-for="reversed in [true, false]"
          :key="String(reversed)"
          :icon="arrowIcon(reversed)"
          :aria-label="directionLabel(item, reversed)"
          :title="directionLabel(item, reversed)"
          :aria-pressed="isActive(item) && isReversed === reversed"
          :data-direction="reversed ? 'reversed' : 'default'"
          :data-sort="item.value"
          :variant="isActive(item) && isReversed === reversed ? 'tonal' : 'plain'"
          :color="isActive(item) && isReversed === reversed ? 'primary' : undefined"
          size="small"
          density="compact"
          @click.stop="choose(item, reversed)"
        ></v-btn>
      </div>
    </v-list>
  </v-menu>
</template>
<script>
import { selectSort, sortLabel, sortReversed } from "common/sort";

export default {
  name: "PSortMenu",
  props: {
    options: { type: Array, required: true },
    modelValue: { type: Object, required: true },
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
    // arrowIcon points down for the order an option describes and up for its reverse.
    arrowIcon(reversed) {
      return reversed ? "mdi-arrow-up" : "mdi-arrow-down";
    },
    // isActive matches a menu entry including the oldest date alias.
    isActive(item) {
      return this.modelValue.order === item.value || (item.value === "newest" && this.modelValue.order === "oldest");
    },
    // directionLabel describes the result of selecting a direction arrow.
    directionLabel(item, reversed) {
      return sortLabel(selectSort(this.modelValue, item, reversed), item);
    },
    // choose closes the menu and emits only a changed sort selection.
    choose(item, reversed) {
      if (this.disabled) {
        return;
      }
      const next = selectSort(this.modelValue, item, reversed);
      this.open = false;
      if (next.order !== this.modelValue.order || next.reverse !== this.modelValue.reverse) {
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
