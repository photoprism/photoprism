<template>
  <div ref="page" tabindex="-1" class="p-page p-page-people" :class="$config.aclClasses('people')">
    <v-tabs v-model="active" elevation="0" grow bg-color="secondary" :height="$vuetify.display.smAndDown ? 48 : 64" class="bg-transparent p-page__navigation">
      <v-tab v-for="t in tabs" :id="'tab-' + t.name" :key="t.name" :aria-label="t.label" :class="t.class" ripple @click.stop.prevent="changePath(t.path)">
        <v-icon v-if="$vuetify.display.smAndDown" :title="t.label">{{ t.icon }}</v-icon>
        <template v-else>
          <v-icon :size="18" start>{{ t.icon }}</v-icon>
          {{ t.label }}
        </template>
        <v-badge v-if="t.count" color="surface-variant" inline :content="t.count"></v-badge>
      </v-tab>
    </v-tabs>

    <v-tabs-window v-model="active">
      <v-tabs-window-item v-for="(t, index) in tabs" :key="t.name" eager>
        <component :is="t.component" :static-filter="t.filter" :active="active === index" @update-face-count="onUpdateFaceCount"></component>
      </v-tabs-window-item>
    </v-tabs-window>
  </div>
</template>

<script>
import Recognized from "page/people/recognized.vue";
import NewFaces from "page/people/new.vue";
import ReviewFaces from "page/people/review.vue";
import { markRaw } from "vue";

export default {
  name: "PPagePeople",
  expose: ["onShortCut"],
  data() {
    const config = this.$config.values;
    const isDemo = this.$config.get("demo");
    const isPublic = this.$config.get("public");
    const isReadOnly = this.$config.get("readonly");

    const tabs = [
      {
        name: "people",
        component: markRaw(Recognized),
        filter: { files: 1, type: "person" },
        label: this.$gettext("Recognized"),
        class: "",
        path: "/people",
        icon: "mdi-account-multiple",
        count: 0,
      },
    ];

    if (this.$config.allow("people", "manage")) {
      tabs.push({
        name: "people_faces",
        component: markRaw(NewFaces),
        filter: { markers: true, unknown: true },
        label: this.$gettext("New"),
        class: "",
        path: "/people/new",
        icon: "mdi-account-plus",
        count: 0,
      });
    }

    if (this.$config.feature("people") && this.$config.allow("people", "manage") && this.$config.allow("files", "update")) {
      tabs.push({
        name: "people_review",
        component: markRaw(ReviewFaces),
        filter: {},
        label: this.$gettext("Review Faces"),
        class: "tab-face-review",
        path: "/people/review",
        icon: "mdi-face-recognition",
        count: 0,
      });
    }

    let active = 0;

    if (typeof this.$route.name === "string" && this.$route.name !== "") {
      active = tabs.findIndex((t) => t.name === this.$route.name);
    }

    if (active < 0) {
      active = 0;
    }

    return {
      tabs: tabs,
      demo: isDemo,
      public: isPublic,
      config: config,
      readonly: isReadOnly,
      active: active,
      rtl: this.$isRtl,
    };
  },
  watch: {
    $route() {
      if (!this.$view.isActive(this)) {
        return;
      }

      this.$view.focus(this.$refs?.page);

      this.openTab();
    },
  },
  mounted() {
    this.$view.enter(this, this.$refs?.page);
    this.openTab();
  },
  unmounted() {
    this.$view.leave(this);
  },
  methods: {
    onShortCut(ev) {
      switch (ev.code) {
        case "KeyF":
          this.$view.focus(this.$refs?.page, ".v-window-item--active .input-search input", true);
          return true;
      }
    },
    openTab() {
      const activeTab = this.tabs.findIndex((t) => t.name === this.$route.name);

      if (activeTab > -1 && this.active !== activeTab) {
        this.active = activeTab;
      }
    },
    onUpdateFaceCount(count) {
      this.tabs[1].count = count;
    },
    changePath(path) {
      if (this.$route.path !== path) {
        this.$router.replace(path);
      }
    },
  },
};
</script>
