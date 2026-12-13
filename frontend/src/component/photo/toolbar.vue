<template>
  <v-form
    ref="form"
    validate-on="invalid-input"
    autocomplete="off"
    class="p-photo-toolbar"
    accept-charset="UTF-8"
    :class="{ embedded: embedded }"
    @submit.prevent="updateQuery()"
  >
    <v-toolbar
      :density="$vuetify.display.smAndDown && !embedded ? 'compact' : 'default'"
      :height="embedded ? 45 : undefined"
      class="page-toolbar"
      color="secondary"
    >
      <template v-if="!embedded">
        <v-text-field
          :model-value="filter.q"
          :density="density"
          hide-details
          clearable
          single-line
          overflow
          rounded="pill"
          variant="solo-filled"
          color="surface-variant"
          validate-on="invalid-input"
          autocorrect="off"
          autocapitalize="none"
          autocomplete="off"
          :placeholder="$gettext('Search')"
          class="input-search background-inherit elevation-0"
          :class="{ 'input-search--expanded': expanded }"
          @update:model-value="
            (v) => {
              updateFilter({ q: v });
            }
          "
          @keyup.enter="() => onUpdate()"
          @keyup.esc.exact="() => hideExpansionPanel()"
          @click:clear="
            () => {
              onUpdate({ q: '' });
            }
          "
        >
          <template #prepend-inner>
            <p-input-action
              icon="mdi-tune"
              :label="$gettext('Search Filters')"
              :aria-expanded="expanded ? 'true' : 'false'"
              class="action-search-filters"
              @click.stop="toggleExpansionPanel"
            ></p-input-action>
          </template>
          <template #append-inner>
            <p-input-action v-if="filter.latlng" icon="mdi-map-marker-off" :label="$gettext('Remove Location')" @click.stop="clearLocation"></p-input-action>
            <p-sort-menu :options="sortOptions" :model-value="filter.order" :disabled="loading || paginating" @update:model-value="(order) => onUpdate({ order })"></p-sort-menu>
          </template>
        </v-text-field>

        <v-menu v-if="$vuetify.display.smAndDown" :open-on-hover="openOnHover" class="action-menu">
          <template #activator="{ props }">
            <v-btn
              v-bind="props"
              :title="$gettext('Toggle View')"
              :aria-label="$gettext('Toggle View')"
              :icon="settings.view === 'cards' ? 'mdi-view-column' : settings.view === 'list' ? 'mdi-view-list' : 'mdi-view-comfy'"
              variant="plain"
              rounded="pill"
              border
              class="action-view ms-1"
            ></v-btn>
          </template>
          <v-list :aria-label="$gettext('View')" bg-color="navigation" density="compact" slim nav class="action-menu__list">
            <v-list-item
              v-for="item in viewOptions"
              :key="item.value"
              :title="item.text"
              :prepend-icon="item.icon"
              role="button"
              :aria-pressed="settings.view === item.value"
              :active="settings.view === item.value"
              color="primary"
              class="action-menu__item"
              :class="'action-view-' + item.value"
              @click="setView(item.value)"
            ></v-list-item>
          </v-list>
        </v-menu>

        <v-btn-toggle
          v-else
          :model-value="settings.view"
          :title="$gettext('Toggle View')"
          :density="$vuetify.display.smAndDown ? 'comfortable' : 'default'"
          base-color="secondary"
          variant="flat"
          rounded="pill"
          mandatory
          border
          group
          class="ms-1"
        >
          <v-btn value="cards" icon="mdi-view-column" class="ps-1 action-view-cards" @click="setView('cards')"></v-btn>
          <v-btn v-if="listView" value="list" icon="mdi-view-list" class="action-view-list" @click="setView('list')"></v-btn>
          <v-btn value="mosaic" icon="mdi-view-comfy" class="pe-1 action-view-mosaic" @click="setView('mosaic')"></v-btn>
        </v-btn-toggle>

        <v-btn
          v-if="canDelete && context === contexts.Archive && config.count.archived > 0"
          :title="$gettext('Delete All')"
          icon="mdi-delete-sweep"
          class="action-delete-all ms-1"
          @click.stop="deleteAll"
        >
        </v-btn>

        <p-action-menu v-if="$vuetify.display.mdAndUp" :items="menuActions" button-class="ms-1"></p-action-menu>
      </template>
      <template v-else>
        <v-spacer></v-spacer>
        <v-btn v-if="canAccessLibrary" icon :title="$gettext('Browse')" class="action-browse" @click.stop="onBrowse">
          <v-icon size="20">mdi-tab</v-icon>
        </v-btn>
        <v-btn v-if="onClose !== undefined" icon :title="$gettext('Close')" class="action-close" @click.stop="onClose">
          <v-icon>mdi-close</v-icon>
        </v-btn>
      </template>
    </v-toolbar>

    <div class="toolbar-expansion-panel">
      <v-expand-transition>
        <v-card v-show="expanded" flat color="secondary">
          <v-card-text class="dense">
            <v-row class="align-center" density="compact">
              <v-col v-if="showMediaType" cols="12" sm="6" md="3" class="p-media-type-select">
                <v-select
                  :model-value="fixedMediaType || filter.type"
                  :label="$gettext('Type')"
                  :disabled="loading && !fixedMediaType"
                  :readonly="!!fixedMediaType"
                  :menu-props="{ maxHeight: 400 }"
                  single-line
                  hide-details
                  variant="solo-filled"
                  :density="density"
                  :items="mediaOptions"
                  item-title="text"
                  item-value="value"
                  @update:model-value="(v) => onUpdate({ type: v })"
                ></v-select>
              </v-col>
              <v-col cols="12" sm="6" md="3" class="p-countries-select">
                <v-select
                  :model-value="filter.country"
                  :label="$gettext('Country')"
                  :menu-props="{ maxHeight: 346 }"
                  single-line
                  hide-details
                  variant="solo-filled"
                  :density="density"
                  :items="countryOptions"
                  item-title="Name"
                  item-value="ID"
                  class="input-countries"
                  @update:model-value="
                    (v) => {
                      onUpdate({ country: v });
                    }
                  "
                >
                </v-select>
              </v-col>
              <v-col cols="12" sm="6" md="3" class="p-camera-select">
                <v-select
                  :model-value="filter.camera"
                  :label="$gettext('Camera')"
                  :menu-props="{ maxHeight: 346 }"
                  single-line
                  hide-details
                  variant="solo-filled"
                  :density="density"
                  :items="cameraOptions"
                  item-title="Name"
                  item-value="ID"
                  @update:model-value="
                    (v) => {
                      onUpdate({ camera: v });
                    }
                  "
                >
                </v-select>
              </v-col>
              <v-col cols="12" sm="6" md="3" class="p-view-select">
                <v-select
                  id="viewSelect"
                  :model-value="settings.view"
                  :label="$gettext('View')"
                  single-line
                  hide-details
                  variant="solo-filled"
                  :density="density"
                  :items="viewOptions"
                  item-title="text"
                  item-value="value"
                  @update:model-value="
                    (v) => {
                      setView(v);
                    }
                  "
                >
                </v-select>
              </v-col>
              <v-col cols="12" sm="6" md="3" class="p-year-select">
                <v-select
                  :model-value="filter.year"
                  :label="$gettext('Year')"
                  :menu-props="{ maxHeight: 346 }"
                  single-line
                  variant="solo-filled"
                  :density="density"
                  :items="yearOptions()"
                  item-title="text"
                  item-value="value"
                  @update:model-value="
                    (v) => {
                      onUpdate({ year: v });
                    }
                  "
                >
                </v-select>
              </v-col>
              <v-col cols="12" sm="6" md="3" class="p-month-select">
                <v-select
                  :model-value="filter.month"
                  :label="$gettext('Month')"
                  :menu-props="{ maxHeight: 346 }"
                  single-line
                  variant="solo-filled"
                  :density="density"
                  :items="monthOptions()"
                  item-title="text"
                  item-value="value"
                  @update:model-value="
                    (v) => {
                      onUpdate({ month: v });
                    }
                  "
                >
                </v-select>
              </v-col>
              <!-- v-col cols="12" sm="6" md="3" class="p-lens-select">
                <v-select @change="dropdownChange"
                          :label="labels.lens"
                          flat
                          variant="solo-filled"
                          hide-details
                          color="surface-variant"
                          bg-color="secondary-light"
                          item-value="ID"
                          item-title="Model"
                          v-model="filter.lens"
                          :items="lensOptions">
                </v-select>
            </v-col -->
              <v-col cols="12" sm="6" md="3" class="p-color-select">
                <v-select
                  :model-value="filter.color"
                  :label="$gettext('Color')"
                  :menu-props="{ maxHeight: 346 }"
                  single-line
                  hide-details
                  variant="solo-filled"
                  :density="density"
                  :items="colorOptions()"
                  item-title="Name"
                  item-value="Slug"
                  @update:model-value="
                    (v) => {
                      onUpdate({ color: v });
                    }
                  "
                >
                </v-select>
              </v-col>
              <v-col cols="12" sm="6" md="3" class="p-category-select">
                <v-select
                  :model-value="filter.label"
                  :label="$gettext('Category')"
                  :menu-props="{ maxHeight: 346 }"
                  single-line
                  hide-details
                  variant="solo-filled"
                  :density="density"
                  :items="categoryOptions"
                  item-title="Name"
                  item-value="Slug"
                  @update:model-value="
                    (v) => {
                      onUpdate({ label: v });
                    }
                  "
                >
                </v-select>
              </v-col>
            </v-row>
          </v-card-text>
        </v-card>
      </v-expand-transition>
    </div>
    <p-confirm-dialog
      :visible="dialog.delete"
      :text="$gettext(`Delete all?`)"
      :action="$gettext('Yes')"
      icon="mdi-delete-sweep-outline"
      @close="dialog.delete = false"
      @confirm="batchDelete"
    >
    </p-confirm-dialog>
  </v-form>
</template>
<script>
import * as options from "options/options";
import { fixedPhotoType, photoTypeOptions } from "common/photo-types";
import $api from "common/api";
import $notify from "common/notify";
import links from "common/links";
import Photo from "model/photo";
import * as contexts from "options/contexts";

import PSortMenu from "component/sort/menu.vue";

import PActionMenu from "component/action/menu.vue";
import PConfirmDialog from "component/confirm/dialog.vue";

export default {
  name: "PPhotoToolbar",
  components: {
    PSortMenu,
    PActionMenu,
    PConfirmDialog,
  },
  props: {
    loading: { type: Boolean, default: false },
    paginating: { type: Boolean, default: false },
    sortOptions: { type: Array, default: () => [] },
    context: {
      type: String,
      default: contexts.Photos,
    },
    filter: {
      type: Object,
      default: () => {},
    },
    staticFilter: {
      type: Object,
      default: () => {},
    },
    updateFilter: {
      type: Function,
      default: () => {},
    },
    updateQuery: {
      type: Function,
      default: () => {},
    },
    settings: {
      type: Object,
      default: () => {},
    },
    refresh: {
      type: Function,
      default: () => {},
    },
    onClose: {
      type: Function,
      default: undefined,
    },
    embedded: {
      type: Boolean,
      default: false,
    },
  },
  data() {
    const features = this.$config.getSettings().features;
    const readonly = this.$config.get("readonly");

    return {
      contexts,
      expanded: false,
      experimental: this.$config.get("experimental"),
      isFullScreen: !!document.fullscreenElement,
      isSuperAdmin: this.$session.isSuperAdmin(),
      config: this.$config.values,
      readonly: readonly,
      canUpload: !readonly && !this.embedded && this.$config.allow("files", "upload") && features.upload,
      canDelete: !readonly && !this.embedded && this.$config.allow("photos", "delete") && features.delete,
      canAccessLibrary: this.$config.allow("photos", "access_library"),
      featSettings: features.settings,
      listView: this.$config.getSettings()?.search?.listView,
      all: {
        countries: [{ ID: "", Name: this.$gettext("All Countries") }],
        cameras: [{ ID: 0, Name: this.$gettext("All Cameras") }],
        lenses: [{ ID: 0, Name: this.$gettext("All Lenses") }],
        colors: [{ Slug: "", Name: this.$gettext("All Colors") }],
        categories: [{ Slug: "", Name: this.$gettext("All Categories") }],
        months: [{ value: 0, text: this.$gettext("All Months") }],
        years: [{ value: 0, text: this.$gettext("All Years") }],
      },
      dialog: {
        delete: false,
      },
    };
  },
  computed: {
    // openOnHover reflects the current accessibility preference.
    openOnHover() {
      return this.$util.shouldOpenOnHover();
    },
    density() {
      return this.$vuetify.display.smAndDown ? "compact" : "comfortable";
    },
    // countryOptions returns the country filter options, with a localized name for the "zz" code.
    countryOptions() {
      const countries = this.config.countries.map((c) => (c.ID === "zz" ? { ...c, Name: this.$gettext("Unknown") } : c));
      return this.all.countries.concat(countries);
    },
    cameraOptions() {
      return this.all.cameras.concat(this.config.cameras);
    },
    categoryOptions() {
      return this.all.categories.concat(this.config.categories);
    },
    // viewOptions returns the enabled display modes and their icons.
    viewOptions() {
      const views = [{ value: "cards", text: this.$gettext("Cards"), icon: "mdi-view-column" }];
      if (this.$config.getSettings()?.search?.listView) {
        views.push({ value: "list", text: this.$gettext("List"), icon: "mdi-view-list" });
      }
      views.push({ value: "mosaic", text: this.$gettext("Mosaic"), icon: "mdi-view-comfy" });
      return views;
    },
    // fixedMediaType identifies the media type enforced by the current page.
    fixedMediaType() {
      return fixedPhotoType(this.staticFilter, this.filter?.q);
    },
    // showMediaType shows the selector on filterable photo pages.
    showMediaType() {
      return !this.embedded && this.mediaOptions.length > 0;
    },
    // mediaOptions returns the supported translated media filter values.
    mediaOptions() {
      if (this.fixedMediaType) {
        return options.PhotoTypes().filter((item) => item.value === this.fixedMediaType);
      }
      const types = photoTypeOptions(this.staticFilter, this.filter?.q);
      return types.length ? [{ value: "", text: this.$gettext("All Media") }, ...types] : [];
    },
  },
  methods: {
    showExpansionPanel() {
      if (!this.expanded) {
        this.expanded = true;
      }
    },
    hideExpansionPanel() {
      if (this.expanded) {
        this.expanded = false;
      }
    },
    toggleExpansionPanel() {
      this.expanded = !this.expanded;
    },
    menuActions() {
      return [
        {
          name: "refresh",
          icon: "mdi-refresh",
          text: this.$gettext("Refresh"),
          shortcut: "Ctrl-R",
          visible: true,
          click: () => {
            this.refresh();
          },
        },
        {
          name: "upload",
          icon: "mdi-cloud-upload",
          text: this.$gettext("Upload") + "…",
          shortcut: "Ctrl-U",
          visible: this.canUpload && this.context !== contexts.Archive && this.context !== contexts.Hidden,
          click: () => {
            this.showUpload();
          },
        },
        {
          name: "docs",
          icon: "mdi-book-open-page-variant-outline",
          text: this.$gettext("Get Started"),
          visible: this.context !== contexts.Hidden,
          href: links.firstSteps,
          target: "_blank",
        },
        {
          name: "troubleshooting",
          icon: "mdi-book-open-page-variant-outline",
          text: this.$gettext("Troubleshooting"),
          visible: this.context === contexts.Hidden,
          href: links.missingPictures,
          target: "_blank",
        },
      ];
    },
    colorOptions() {
      return this.all.colors.concat(options.Colors());
    },
    monthOptions() {
      return this.all.months.concat(options.Months());
    },
    yearOptions() {
      return this.all.years.concat(options.IndexedYears());
    },
    setView(name) {
      if (name) {
        if (name === "list" && !this.listView) {
          name = "mosaic";
        }
        this.hideExpansionPanel();
        this.refresh({ view: name });
      }
    },
    showUpload() {
      this.$event.publish("dialog.upload");
    },
    deleteAll() {
      if (!this.canDelete) {
        return;
      }

      this.dialog.delete = true;
    },
    clearLocation() {
      this.$router.push({ name: "browse" });
    },
    onBrowse() {
      const route = { name: "places_browse", query: this.staticFilter };

      if (this.$isMobile) {
        this.$router.push(route);
      } else {
        // Open in a new tab on desktop browsers.
        const routeUrl = this.$router.resolve(route).href;

        if (routeUrl) {
          this.$util.openUrl(routeUrl);
        }
      }
    },
    onUpdate(v) {
      this.updateQuery(v);
    },
    batchDelete() {
      if (!this.canDelete) {
        return;
      }

      this.dialog.delete = false;

      $api.post("batch/photos/delete", { all: true }).then(() => this.onDeleted());
    },
    onDeleted() {
      $notify.success(this.$gettext("Permanently deleted"));
      Photo.clearCache();
      this.$clipboard.clear();
    },
  },
};
</script>
