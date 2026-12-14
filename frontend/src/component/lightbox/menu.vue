<template>
  <div v-if="activator" class="p-lightbox-menu">
    <v-menu
      ref="menu"
      :model-value="visible"
      :open-on-hover="openOnHover"
      :activator="activator"
      :attach="attach"
      class="p-action-menu action-menu action-menu--lightbox"
      @update:model-value="onMenu"
    >
      <v-list slim nav density="compact" class="action-menu__list">
        <v-list-item
          v-for="action in displayedActions"
          :key="action.name"
          :value="action.name"
          :prepend-icon="action.icon"
          :title="action.text"
          :class="action.class ? action.class : 'action-' + action.name"
          :to="action.to ? action.to : undefined"
          :href="action.href ? action.href : undefined"
          :link="true"
          :target="action.target ? '_blank' : '_self'"
          :disabled="action.name === 'share' ? shareDisabled : action.disabled"
          :nav="true"
          class="action-menu__item"
          @click="action.click"
        >
          <template v-if="action.shortcut && !$isMobile" #append>
            <div class="action-menu__shortcut">{{ action.shortcut }}</div>
          </template>
        </v-list-item>
      </v-list>
    </v-menu>
  </div>
</template>
<script>
import { inertWhenClosed } from "common/menu";

export default {
  name: "PLightboxMenu",
  props: {
    items: {
      type: Function,
      default: () => [],
    },
    shareDisabled: { type: Boolean, default: false },
    activator: {
      type: HTMLElement,
      default: null,
    },
    attach: {
      type: String,
      default: ".v-dialog--lightbox.v-overlay--active",
    },
  },
  emits: ["show", "hide"],
  expose: ["show", "hide", "toggle"],
  data() {
    return {
      visible: false,
    };
  },
  computed: {
    // displayedActions reflects action availability while the menu is open.
    displayedActions() {
      return this.visible ? this.items().filter((action) => action.visible) : [];
    },
    // openOnHover reactively reflects the user's menu open-on-hover preference so a settings
    // change applies without a page reload (persistent menus keep no mount-time snapshot).
    openOnHover() {
      return this.$util.shouldOpenOnHover();
    },
  },
  watch: {
    // visible makes the closed menu inert, so a pointer resting over it cannot open it again.
    visible(value) {
      inertWhenClosed(this.$refs.menu, value);
    },
  },
  methods: {
    // show opens the action menu for the current slide.
    show() {
      this.visible = true;
      this.$emit("show");
    },
    // hide closes the action menu.
    hide() {
      this.visible = false;
      this.$emit("hide");
    },
    toggle() {
      if (this.visible) {
        this.hide();
      } else {
        this.show();
      }
    },
    onMenu(show) {
      if (show) {
        this.show();
      } else {
        this.hide();
      }
    },
  },
};
</script>
