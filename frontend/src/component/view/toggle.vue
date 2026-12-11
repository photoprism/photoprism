<template>
  <v-menu v-if="menu || $vuetify.display.smAndDown" ref="menu" v-model="open" :open-on-hover="openOnHover" class="action-menu">
    <template #activator="{ props }">
      <v-btn
        v-bind="props"
        :title="$gettext('Toggle View')"
        :aria-label="$gettext('Toggle View')"
        :icon="current.icon"
        variant="plain"
        rounded="pill"
        :border="border"
        class="action-view"
        :class="buttonClass"
      ></v-btn>
    </template>
    <v-list :aria-label="$gettext('View')" bg-color="navigation" density="compact" slim nav class="action-menu__list" :class="listClass">
      <v-list-item
        v-for="item in options"
        :key="item.value"
        :title="item.text"
        :prepend-icon="item.icon"
        role="button"
        :aria-pressed="modelValue === item.value"
        :active="modelValue === item.value"
        color="primary"
        class="action-menu__item"
        :class="'action-view-' + item.value"
        @click="select(item.value)"
      ></v-list-item>
    </v-list>
  </v-menu>

  <v-btn-toggle
    v-else
    :model-value="modelValue"
    :title="$gettext('Toggle View')"
    density="default"
    base-color="secondary"
    variant="flat"
    rounded="pill"
    mandatory
    border
    group
    class="p-view-toggle"
    :class="buttonClass"
  >
    <v-btn
      v-for="(item, index) in options"
      :key="item.value"
      :value="item.value"
      :icon="item.icon"
      :aria-label="item.text"
      :class="['action-view-' + item.value, { 'ps-1': index === 0, 'pe-1': index === options.length - 1 }]"
      @click="select(item.value)"
    ></v-btn>
  </v-btn-toggle>
</template>
<script>
import { inertWhenClosed } from "common/menu";
import { ViewOptions } from "options/options";

export default {
  name: "PViewToggle",
  props: {
    modelValue: { type: String, default: "cards" },
    listView: { type: Boolean, default: false },
    menu: { type: Boolean, default: false },
    border: { type: Boolean, default: true },
    buttonClass: { type: [String, Object, Array], default: "" },
    listClass: { type: [String, Object, Array], default: "" },
  },
  emits: ["update:modelValue"],
  // data initializes the menu visibility.
  data() {
    return { open: false };
  },
  computed: {
    // openOnHover reflects the current accessibility preference.
    openOnHover() {
      return this.$util.shouldOpenOnHover();
    },
    // options returns the selectable views.
    options() {
      return ViewOptions(this.listView);
    },
    // current returns the shown view, which may be the list view even when it is not offered.
    current() {
      return ViewOptions(true).find((item) => item.value === this.modelValue) || this.options[0];
    },
  },
  watch: {
    // open makes the closed menu inert, so a pointer resting over it cannot open it again.
    open(value) {
      inertWhenClosed(this.$refs.menu, value);
    },
  },
  methods: {
    // select reports the chosen view.
    select(view) {
      this.$emit("update:modelValue", view);
    },
  },
};
</script>
