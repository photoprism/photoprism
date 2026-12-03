<template>
  <div ref="page" tabindex="-1" class="p-page p-page-albums not-selectable" :class="$config.aclClasses('albums')">
    <v-form ref="form" validate-on="invalid-input" class="p-albums-search p-page__navigation" @submit.prevent="updateQuery()">
      <v-toolbar flat :density="$vuetify.display.smAndDown ? 'compact' : 'default'" color="secondary" class="page-toolbar">
        <v-text-field
          :model-value="filter.q"
          :density="density"
          hide-details
          clearable
          overflow
          single-line
          rounded="pill"
          variant="solo-filled"
          color="surface-variant"
          validate-on="invalid-input"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="none"
          :placeholder="$gettext('Search')"
          class="input-search background-inherit elevation-0"
          :class="{ 'input-search--expanded': expanded, 'input-search--focus': !canExpand }"
          @update:model-value="
            (v) => {
              updateFilter({ q: v });
            }
          "
          @keyup.enter="() => updateQuery()"
          @keyup.esc.exact="() => hideExpansionPanel()"
          @click:clear="
            () => {
              updateQuery({ q: '' });
            }
          "
        >
          <template #prepend-inner>
            <p-input-action
              v-if="canExpand"
              icon="mdi-tune"
              :label="$gettext('Search Filters')"
              :aria-expanded="expanded ? 'true' : 'false'"
              class="action-search-filters"
              @click.stop="toggleExpansionPanel"
            ></p-input-action>
            <v-icon v-else icon="mdi-magnify"></v-icon>
          </template>
          <template #append-inner>
            <p-sort-menu :options="sortOptions" :model-value="filter" :disabled="loading || !listen" @update:model-value="updateQuery"></p-sort-menu>
          </template>
        </v-text-field>

        <v-btn
          v-if="canManage && staticFilter.type === 'album'"
          :title="$gettext('Add Album')"
          icon="mdi-plus"
          class="action-add ms-1"
          @click.prevent="create()"
        ></v-btn>

        <p-action-menu v-if="$vuetify.display.mdAndUp" :items="menuActions" button-class="ms-1"></p-action-menu>
      </v-toolbar>

      <div class="toolbar-expansion-panel">
        <v-expand-transition>
          <v-card v-show="expanded" flat color="secondary">
            <v-card-text class="dense">
              <v-row density="compact">
                <v-col cols="12" sm="6" class="p-year-select">
                  <v-select
                    :model-value="filter.year"
                    :label="$gettext('Year')"
                    :disabled="context === contexts.State"
                    :menu-props="{ maxHeight: 346 }"
                    single-line
                    hide-details
                    variant="solo-filled"
                    :density="density"
                    :items="yearOptions()"
                    item-title="text"
                    item-value="value"
                    @update:model-value="
                      (v) => {
                        updateQuery({ year: v });
                      }
                    "
                  >
                  </v-select>
                </v-col>
                <v-col cols="12" sm="6" class="p-category-select">
                  <v-select
                    :model-value="filter.category"
                    :label="$gettext('Category')"
                    :menu-props="{ maxHeight: 346 }"
                    single-line
                    hide-details
                    variant="solo-filled"
                    :density="density"
                    :items="categories"
                    item-title="text"
                    item-value="value"
                    @update:model-value="
                      (v) => {
                        updateQuery({ category: v });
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
    </v-form>

    <div v-if="loading" class="p-page__loading">
      <p-loading></p-loading>
    </div>
    <div v-else class="p-page__content">
      <p-scroll :hide-panel="hideExpansionPanel" :load-more="loadMore" :load-disabled="scrollDisabled" :load-distance="scrollDistance" :loading="loading">
      </p-scroll>

      <p-album-clipboard
        :refresh="refresh"
        :selection="selection"
        :share="share"
        :edit="edit"
        :clear-selection="clearSelection"
        :context="context"
      ></p-album-clipboard>

      <div v-if="results.length === 0" class="pa-3">
        <v-alert color="surface-variant" icon="mdi-lightbulb-outline" class="no-results" variant="outlined">
          <div class="font-weight-bold">
            {{ $gettext(`No albums found`) }}
          </div>
          <div class="mt-2">
            {{ $gettext(`Try again using other filters or keywords.`) }}
            <template v-if="staticFilter.type === 'album'">
              {{ $gettext(`After selecting pictures from search results, you can add them to an album using the context menu.`) }}
            </template>
            <template v-else>
              {{ $gettext(`Your library is continuously analyzed to automatically create albums of special moments, trips, and places.`) }}
            </template>
          </div>
        </v-alert>

        <div v-if="canManage && staticFilter.type === 'album' && config.count.albums === 0" class="d-flex justify-center mt-8 mb-4">
          <v-btn color="button" rounded variant="flat" class="action-add" @click.prevent="create">
            {{ $gettext(`Add Album`) }}
          </v-btn>
        </div>
      </div>
      <div v-else class="v-row search-results album-results cards-view" :class="{ 'select-results': selection.length > 0 }">
        <div v-for="(album, index) in results" :key="album.UID" ref="items" class="v-col-6 v-col-sm-4 v-col-md-3 v-col-xl-2">
          <div
            :data-uid="album.UID"
            class="result not-selectable"
            :class="album.classes(selection.includes(album.UID))"
            @contextmenu.stop="onContextMenu($event, index)"
          >
            <div
              :key="album.UID"
              :title="album.Title"
              :style="`background-image: url(${album.thumbnailUrl('tile_500')})`"
              class="preview"
              @touchstart.passive="input.touchStart($event, index)"
              @touchend.stop="onClick($event, index)"
              @mousedown.stop.prevent="input.mouseDown($event, index)"
              @click.stop.prevent="onClick($event, index)"
            >
              <div class="preview__overlay"></div>
              <button
                v-if="canShare && album.LinkCount > 0"
                class="action-share"
                @touchstart.stop="input.touchStart($event, index)"
                @touchend.stop="onShare($event, index)"
                @touchmove.stop.prevent
                @click.stop.prevent="onShare($event, index)"
              >
                <i class="mdi mdi-share-variant" />
              </button>
              <button
                class="input-select"
                @touchstart.stop="input.touchStart($event, index)"
                @touchend.stop="onSelect($event, index)"
                @touchmove.stop.prevent
                @click.stop.prevent="onSelect($event, index)"
              >
                <i class="mdi mdi-check-circle select-on" />
                <i class="mdi mdi-circle-outline select-off" />
              </button>
              <button
                class="input-favorite"
                @touchstart.stop="input.touchStart($event, index)"
                @touchend.stop="toggleLike($event, index)"
                @touchmove.stop.prevent
                @click.stop.prevent="toggleLike($event, index)"
              >
                <i v-if="album.Favorite" class="mdi mdi-star text-favorite select-on" />
                <i v-else class="mdi mdi-star-outline select-off" />
              </button>
              <button
                v-if="canManage && experimental && featPrivate && album.Private"
                class="input-private"
                @touchstart.stop="input.touchStart($event, index)"
                @touchend.stop="onEdit($event, index)"
                @touchmove.stop.prevent
                @click.stop.prevent="onEdit($event, index)"
              >
                <i class="mdi mdi-lock" />
              </button>
            </div>

            <div class="meta">
              <button
                v-if="album.Type === 'month'"
                :title="album.Title"
                class="action-title-edit meta-title text-capitalize"
                :data-uid="album.UID"
                @click.stop.prevent="edit(album)"
              >
                {{ album.getDateString() }}
              </button>
              <button v-else-if="album.Title" :title="album.Title" class="action-title-edit meta-title" :data-uid="album.UID" @click.stop.prevent="edit(album)">
                <bdi>{{ $util.balanceBidi(album.Title) }}</bdi>
              </button>

              <button v-if="album.Description" :title="$gettext('Description')" class="meta-description" @click.exact="edit(album)">
                {{ album.Description }}
              </button>
              <button v-else-if="album.Type === 'album' && !album.PhotoCount" class="meta-description" @click.stop.prevent="$router.push({ name: 'browse' })">
                {{ $gettext(`Add pictures from search results by selecting them.`) }}
              </button>

              <div v-if="album.PhotoCount === 1" class="meta-count" @click.stop.prevent="">
                {{ $gettext(`Contains one picture.`) }}
              </div>
              <div v-else-if="album.PhotoCount > 0" class="meta-count" @click.stop.prevent="">
                {{ $gettext(`Contains %{n} pictures.`, { n: album.PhotoCount }) }}
              </div>

              <div class="meta-details">
                <button v-if="album.Type === 'folder'" :title="'/' + $util.stripBidiControls(album.Path)" class="meta-path" @click.exact="edit(album)">
                  <i class="mdi mdi-folder" />
                  <bdi dir="ltr">/{{ $util.stripBidiControls(album.Path) }}</bdi>
                </button>
                <button v-if="album.Category !== ''" :title="album.Category" class="meta-category" @click.exact="edit(album)">
                  <i class="mdi mdi-tag" />
                  {{ album.Category }}
                </button>
                <button v-if="album.getLocation() !== ''" class="meta-location text-truncate" @click.exact="edit(album)">
                  <i class="mdi mdi-map-marker" />
                  {{ album.getLocation() }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
    <p-share-dialog :visible="dialog.share" :model="model" @upload="webdavUpload" @close="dialog.share = false"></p-share-dialog>
    <p-service-upload
      :visible="dialog.upload"
      :items="{ albums: selection }"
      :model="model"
      @close="dialog.upload = false"
      @confirm="dialog.upload = false"
    ></p-service-upload>
    <p-album-edit-dialog :visible="dialog.edit" :album="model" @close="dialog.edit = false"></p-album-edit-dialog>
  </div>
</template>

<script>
import Album from "model/album";
import { DateTime } from "luxon";
import RestModel from "model/rest";
import { MaxItems } from "common/clipboard";
import $notify from "common/notify";
import { Input, InputInvalid, ClickShort, ClickLong } from "common/input";
import { getAppStorage } from "common/storage";
import { ACTION_CREATED, ACTION_UPDATED, ACTION_DELETED } from "common/event";
import * as options from "options/options";
import * as contexts from "options/contexts";

import { albumOptions, resolveSort, sortParams } from "common/sort";
import PSortMenu from "component/sort/menu.vue";

import PLoading from "component/loading.vue";
import PActionMenu from "component/action/menu.vue";

const appStorage = getAppStorage();

// Maximum number of affected entities reloaded in place per event;
// larger batches set the dirty flag and are refetched lazily instead.
const maxLiveRefetch = 50;

export default {
  name: "PPageAlbums",
  components: {
    PSortMenu,
    PLoading,
    PActionMenu,
  },
  props: {
    staticFilter: {
      type: Object,
      default: () => {},
    },
    defaultOrder: {
      type: String,
      default: "name",
    },
    view: {
      type: String,
      default: "",
    },
  },
  expose: ["onShortCut"],
  // data initializes the page filters and result state.
  data() {
    const query = this.$route.query;
    const routeName = this.$route.name;
    const { order, reverse } = this.resolveSort();
    const q = query["q"] ? query["q"] : "";
    const category = query["category"] ? query["category"] : "";
    const year = query["year"] ? parseInt(query["year"]) : "";
    const filter = { q, category, order, reverse, year };
    const settings = {};
    const features = this.$config.getSettings().features;

    let categories = [{ value: "", text: this.$gettext("All Categories") }];

    if (this.$config.albumCategories().length > 0) {
      categories = categories.concat(
        this.$config.albumCategories().map((cat) => {
          return { value: cat, text: cat };
        })
      );
    }

    return {
      contexts,
      expanded: false,
      experimental: this.$config.get("experimental") && !this.$config.ce(),
      canUpload: this.$config.allow("files", "upload") && features.upload,
      canShare: this.$config.allow("albums", "share") && features.share,
      canManage: this.$config.allow("albums", "manage"),
      canEdit: this.$config.allow("albums", "update"),
      config: this.$config.values,
      isSuperAdmin: this.$session.isSuperAdmin(),
      featShare: features.share,
      featPrivate: features.private,
      featSettings: features.settings,
      categories: categories,
      subscriptions: [],
      listen: false,
      resultsRequest: null, // Identifies the request allowed to update results and loading state.
      dirty: false,
      results: [],
      loading: true,
      scrollDisabled: true,
      scrollDistance: window.innerHeight * 2,
      batchSize: Album.batchSize(),
      offset: 0,
      page: 0,
      selection: [],
      settings: settings,
      q: q,
      filter: filter,
      lastFilter: {},
      routeName: routeName,
      input: new Input(),
      lastId: "",
      dialog: {
        share: false,
        upload: false,
        edit: false,
      },
      model: new Album(false),
      restoreKey: "",
      restoreConsumed: false,
      restoreTargetCount: 0,
      restorePending: 0,
      restoring: false,
      all: {
        years: [{ value: "", text: this.$gettext("All Years") }],
      },
    };
  },
  computed: {
    // sortOptions returns the entries available for this album type.
    sortOptions() {
      return albumOptions(this.staticFilter?.type);
    },
    density() {
      return this.$vuetify.display.smAndDown ? "compact" : "comfortable";
    },
    context: function () {
      if (!this.staticFilter) {
        return contexts.Album;
      }

      if (this.staticFilter.type) {
        return this.staticFilter.type;
      }

      return contexts.Default;
    },
    canExpand: function () {
      return this.canManage && !this.staticFilter["order"];
    },
  },
  watch: {
    // $route restores filters and searches when the active route changes.
    $route() {
      if (!this.$view.isActive(this)) {
        return;
      }

      this.$view.focus(this.$refs?.page);

      const query = this.$route.query;

      this.routeName = this.$route.name;
      this.lastFilter = {};
      this.q = query["q"] ? query["q"] : "";
      this.filter.q = this.q;
      this.filter.category = query["category"] ? query["category"] : "";
      this.filter.year = query["year"] ? parseInt(query["year"]) : "";
      Object.assign(this.filter, this.resolveSort());

      this.initRestoreState();
      this.search();
    },
  },
  created() {
    this.initRestoreState();
    this.search();

    this.subscriptions.push(this.$event.subscribe("albums", (ev, data) => this.onUpdate(ev, data)));
    this.subscriptions.push(this.$event.subscribe("touchmove.top", () => this.refresh()));
    this.subscriptions.push(this.$event.subscribe("touchmove.bottom", () => this.loadMore()));
    this.subscriptions.push(this.$event.subscribe("config.updated", (ev, data) => this.onConfigUpdated(data)));
  },
  mounted() {
    this.$view.enter(this, this.$refs?.page);
  },
  activated() {
    this.initRestoreState();

    if (this.restoring && this.restorePending > 0) {
      this.ensureRestoreTarget();
    }
  },
  // beforeUnmount persists scroll state and disconnects the album view.
  beforeUnmount() {
    this.resultsRequest = null;
    this.persistRestoreState();
    for (let i = 0; i < this.subscriptions.length; i++) {
      this.$event.unsubscribe(this.subscriptions[i]);
    }
  },
  unmounted() {
    this.$view.leave(this);
  },
  methods: {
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
          visible: this.canUpload,
          click: () => {
            this.showUpload();
          },
        },
      ];
    },
    onShortCut(ev) {
      switch (ev.code) {
        case "Escape":
          if (document.activeElement instanceof HTMLInputElement) {
            document.activeElement.blur();
          }
          this.hideExpansionPanel();
          return true;
        case "KeyR":
          this.refresh();
          return true;
        case "KeyF":
          if (ev.shiftKey) {
            this.showExpansionPanel();
          }
          this.$view.focus(this.$refs?.form, ".input-search input", true);
          return true;
        case "KeyU":
          if (this.$config.allow("files", "upload") && this.$config.feature("upload")) {
            this.$event.publish("dialog.upload");
          }
          return true;
      }
    },
    toggleExpansionPanel() {
      if (!this.canExpand) {
        return;
      }

      this.expanded = !this.expanded;
    },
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
    onConfigUpdated(data) {
      if (!data || !data.config?.albumCategories) {
        return;
      }

      const c = data.config.albumCategories;

      this.categories = [{ value: "", text: this.$gettext("All Categories") }];

      if (c.length > 0) {
        this.categories = this.categories.concat(
          c.map((cat) => {
            return { value: cat, text: cat };
          })
        );
      }
    },
    yearOptions() {
      return this.all.years.concat(options.IndexedYears());
    },
    // resolveSort restores the preference independently for each album type.
    resolveSort() {
      const type = this.staticFilter?.type;
      return resolveSort(this.$route.query, appStorage, { order: "albums.order." + type, reverse: "albums.reverse." + type }, albumOptions(type), this.defaultOrder);
    },
    searchCount() {
      if (this.restoring && this.restoreTargetCount > 0) {
        const cap = Album.restoreCap(this.batchSize);
        const desired = Math.max(this.batchSize, this.restoreTargetCount);
        const buffered = desired + this.batchSize;

        if (cap > 0) {
          return Math.min(cap, buffered);
        }

        return buffered;
      }

      const storedOffset = parseInt(appStorage.getItem("albums.offset"));

      if (this.offset > 0 || !Number.isFinite(storedOffset) || storedOffset <= 0) {
        return this.batchSize;
      }

      const cap = Album.restoreCap(this.batchSize);
      const total = storedOffset + this.batchSize;

      if (cap > 0) {
        return Math.min(cap, total);
      }

      return total;
    },
    setOffset(offset) {
      const value = Number.isFinite(Number(offset)) ? Number(offset) : 0;
      this.offset = value;
      appStorage.setItem("albums.offset", value);
    },
    buildRestoreKey() {
      const staticFilter = JSON.stringify(this.staticFilter) || "";
      const filter = JSON.stringify(this.filter) || "";
      const parts = [this.$route?.name || "", this.view || "", staticFilter, filter];

      return parts.join("|");
    },
    initRestoreState() {
      this.restoreKey = this.buildRestoreKey();

      if (!this.$view.wasBackwardNavigation()) {
        this.restoreConsumed = false;
        this.resetRestoreState();
        return;
      }

      if (this.restoreConsumed) {
        this.restoring = this.restorePending > 0;
        return;
      }

      const state = this.$view.consumeRestoreState(this.restoreKey);
      this.restoreConsumed = true;

      if (!state || typeof state !== "object") {
        this.resetRestoreState();
        return;
      }

      const cap = Album.restoreCap(this.batchSize);
      const count = Number(state.count);
      const offset = Number(state.offset);

      this.restoreTargetCount = Math.max(0, Number.isFinite(count) ? count : 0);

      if (cap > 0 && this.restoreTargetCount > 0) {
        this.restoreTargetCount = Math.min(cap, this.restoreTargetCount);
      }

      this.restorePending = this.restoreTargetCount;
      this.restoring = this.restorePending > 0;

      if (Number.isFinite(offset) && offset >= 0) {
        this.setOffset(offset);
      }
    },
    resetRestoreState() {
      this.restoreTargetCount = 0;
      this.restorePending = 0;
      this.restoring = false;
    },
    finishRestore() {
      if (this.restorePending > 0) {
        return;
      }

      this.restorePending = 0;
      this.restoring = false;

      window.setTimeout(() => {
        if (!this.$view.wasBackwardNavigation()) {
          this.restoreConsumed = false;
        }
      }, 0);
    },
    // ensureRestoreTarget loads another batch when restoring a scroll position.
    ensureRestoreTarget() {
      if (this.restorePending <= 0) {
        this.finishRestore();
        return;
      }

      if (this.scrollDisabled || this.$view.isHidden(this)) {
        this.finishRestore();
        return;
      }

      const request = this.resultsRequest;
      this.$nextTick(() => {
        if (this.resultsRequest === request && this.restorePending > 0) {
          this.loadMore();
        }
      });
    },
    persistRestoreState() {
      const key = this.buildRestoreKey();

      if (!key) {
        return false;
      }

      const hasResults = Array.isArray(this.results) && this.results.length > 0;

      if (!hasResults) {
        this.$view.clearRestoreState(key);
        return false;
      }

      const scrollTop = window.scrollY ?? window.pageYOffset ?? 0;
      const offset = Number.isFinite(this.offset) && this.offset > 0 ? this.offset : this.results.length;

      return this.$view.saveRestoreState(key, {
        filterKey: key,
        count: this.results.length,
        offset: offset,
        scrollTop: Math.max(0, Math.round(scrollTop)),
      });
    },
    share(album) {
      if (!album || !this.canShare) {
        return;
      }

      this.model = album;
      this.dialog.share = true;
    },
    edit(album) {
      if (!album) {
        return;
      } else if (!this.canManage) {
        this.$router.push(album.route(this.view));
        return;
      }

      this.model = album;
      this.dialog.edit = true;
    },
    webdavUpload() {
      if (!this.canShare) {
        return;
      }

      this.dialog.share = false;
      this.dialog.upload = true;
    },
    showUpload() {
      if (!this.canUpload) {
        return;
      }

      // Pre-select manually managed album in upload dialog.
      if (this.context === contexts.Album && this.selection && this.selection.length === 1) {
        return this.model
          .find(this.selection[0])
          .then((m) => this.$event.publish("dialog.upload", { albums: [m] }))
          .catch(() => this.$event.publish("dialog.upload", { albums: [] }));
      } else {
        this.$event.publish("dialog.upload", { albums: [] });
      }
    },
    toggleLike(ev, index) {
      if (!this.canManage) {
        return;
      }

      const inputType = this.input.eval(ev, index);

      if (inputType !== ClickShort) {
        return;
      }

      const album = this.results[index];

      if (!album) {
        return;
      }

      album.toggleLike();
    },
    selectRange(rangeEnd, models) {
      if (!models || !models[rangeEnd] || !(models[rangeEnd] instanceof RestModel)) {
        console.warn("selectRange() - invalid arguments:", rangeEnd, models);
        return;
      }

      let rangeStart = models.findIndex((m) => m.getId() === this.lastId);

      if (rangeStart === -1) {
        this.toggleSelection(models[rangeEnd].getId());
        return 1;
      }

      if (rangeStart > rangeEnd) {
        const newEnd = rangeStart;
        rangeStart = rangeEnd;
        rangeEnd = newEnd;
      }

      for (let i = rangeStart; i <= rangeEnd; i++) {
        this.addSelection(models[i].getId());
      }

      return rangeEnd - rangeStart + 1;
    },
    onEdit(ev, index) {
      if (!this.canManage) {
        return;
      }

      const inputType = this.input.eval(ev, index);

      if (inputType !== ClickShort) {
        return;
      }

      return this.edit(this.results[index]);
    },
    onShare(ev, index) {
      if (!this.canShare) {
        return;
      }

      const inputType = this.input.eval(ev, index);

      if (inputType !== ClickShort) {
        return;
      }

      return this.share(this.results[index]);
    },
    onSelect(ev, index) {
      const inputType = this.input.eval(ev, index);

      if (inputType !== ClickShort) {
        return;
      }

      if (ev.shiftKey) {
        this.selectRange(index, this.results);
      } else {
        this.toggleSelection(this.results[index].getId());
      }
    },
    onClick(ev, index) {
      const inputType = this.input.eval(ev, index);
      const longClick = inputType === ClickLong;

      if (inputType === InputInvalid) {
        return;
      }

      if (longClick || this.selection.length > 0) {
        if (longClick || ev.shiftKey) {
          this.selectRange(index, this.results);
        } else {
          this.toggleSelection(this.results[index].getId());
        }
      } else {
        this.$router.push(this.results[index].route(this.view));
      }
    },
    onContextMenu(ev, index) {
      if (this.$isMobile) {
        ev.preventDefault();
        ev.stopPropagation();

        if (this.results[index]) {
          this.selectRange(index, this.results);
        }
      }
    },
    // loadMoreIfShort fills the viewport after the current results request has finished.
    loadMoreIfShort(request) {
      this.$nextTick(() => {
        if (this.resultsRequest === request && this.$root.$el.clientHeight <= window.document.documentElement.clientHeight + 300) {
          this.loadMore();
        }
      });
    },
    // loadMore fetches the next batch with the active sort and fixed scope.
    loadMore(force = false) {
      const restoring = this.restorePending > 0;

      if (!force && (this.loading || this.scrollDisabled || this.$view.isHidden(this))) {
        return;
      }

      this.scrollDisabled = true;
      this.listen = false;

      let count;
      let offset;

      if (this.dirty) {
        count = (this.page + 2) * this.batchSize;
        offset = 0;
        this.resetRestoreState();
      } else if (restoring) {
        const cap = Album.restoreCap(this.batchSize);
        const buffer = Math.min(this.batchSize, this.restorePending);
        count = Math.min(cap, this.restorePending + buffer);
        offset = this.results.length;
      } else {
        count = this.batchSize;
        offset = this.offset;
      }

      if (!Number.isFinite(count) || count <= 0) {
        count = this.batchSize;
      }

      if (!Number.isFinite(offset) || offset < 0) {
        offset = 0;
      }

      const params = {
        count: count,
        offset: offset,
      };

      Object.assign(params, this.lastFilter);

      if (this.staticFilter) {
        Object.assign(params, this.staticFilter);
      }

      if (offset === 0 && this.dirty) {
        this.results = [];
      }

      let shouldEnsureRestore = false;

      let loadNext = false;
      const request = Symbol();
      this.resultsRequest = request;

      Album.search(sortParams(params))
        .then((resp) => {
          if (this.resultsRequest !== request) {
            return;
          }

          this.results = this.dirty || offset === 0 ? resp.models : this.results.concat(resp.models);

          this.scrollDisabled = resp.count < resp.limit;

          const nextOffset = resp.offset + resp.limit;
          this.setOffset(Number.isFinite(nextOffset) ? nextOffset : this.results.length);

          if (this.scrollDisabled) {
            if (this.results.length > 1) {
              this.$notify.info(this.$gettext("All %{n} albums loaded", { n: this.results.length }));
            }
          } else {
            this.page++;

            loadNext = true;
          }

          if (restoring) {
            this.restorePending = Math.max(0, this.restoreTargetCount - this.results.length);
            this.restoring = this.restorePending > 0;
            shouldEnsureRestore = this.restoring && !this.scrollDisabled;

            if (!this.restoring) {
              this.finishRestore();
            }
          }

          this.$nextTick(() => {
            if (this.resultsRequest === request) {
              this.persistRestoreState();
            }
          });
        })
        .catch(() => {
          if (this.resultsRequest !== request) {
            return;
          }

          this.scrollDisabled = false;
        })
        .finally(() => {
          if (this.resultsRequest !== request) {
            return;
          }

          this.dirty = false;
          this.loading = false;
          this.listen = true;

          if (shouldEnsureRestore) {
            this.ensureRestoreTarget();
          } else if (!this.restoring) {
            this.finishRestore();
          }
          if (loadNext && !shouldEnsureRestore) {
            this.loadMoreIfShort(request);
          }
        });
    },
    updateSettings(props) {
      if (!props || typeof props !== "object" || props.target) {
        return;
      }

      for (const [key, value] of Object.entries(props)) {
        if (!this.settings.hasOwnProperty(key)) {
          continue;
        }
        switch (typeof value) {
          case "string":
            this.settings[key] = value.trim();
            break;
          default:
            this.settings[key] = value;
        }

        appStorage.setItem("albums." + key, this.settings[key]);
      }
    },
    // updateFilter applies recognized filter values.
    updateFilter(props) {
      if (!props || typeof props !== "object" || props.target) {
        return;
      }

      for (const [key, value] of Object.entries(props)) {
        if (!this.filter.hasOwnProperty(key)) {
          continue;
        }
        switch (typeof value) {
          case "string":
            this.filter[key] = value.trim();
            break;
          default:
            this.filter[key] = value;
        }
      }
    },
    // updateQuery replaces the route with the current filter values.
    updateQuery(props) {
      if (this.loading) {
        return false;
      }

      this.updateFilter(props);

      const query = {
        view: this.settings.view,
      };

      Object.assign(query, this.filter);

      for (let key in query) {
        if (query[key] === undefined || !query[key]) {
          delete query[key];
        }
      }

      if (JSON.stringify(this.$route.query) === JSON.stringify(query)) {
        return false;
      }

      this.$router.replace({ query: query });

      return true;
    },
    // searchParams builds the request using the page filters and fixed scope.
    searchParams() {
      const params = {
        count: this.searchCount(),
        offset: this.offset,
      };

      Object.assign(params, this.filter);

      if (this.staticFilter) {
        Object.assign(params, this.staticFilter);
      }

      return sortParams(params);
    },
    reset() {
      this.results = [];
      this.resetRestoreState();
      this.$view.clearRestoreState(this.buildRestoreKey());
    },
    // search replaces the result list for the active album filters.
    search() {
      /**
       * re-creating the last scroll-position should only ever happen when using
       * back-navigation. We therefore reset the remembered scroll-position
       * in any other scenario
       */
      const restoring = this.restoring && this.restoreTargetCount > 0;

      if (!restoring && !this.$view.wasBackwardNavigation()) {
        this.setOffset(0);
        this.resetRestoreState();
      }

      this.scrollDisabled = true;

      // Don't query the same data more than once
      if (!restoring && JSON.stringify(this.lastFilter) === JSON.stringify(this.filter)) {
        // this.$nextTick(() => this.$emit("scrollRefresh"));
        return;
      }

      Object.assign(this.lastFilter, this.filter);

      this.offset = 0;
      this.page = 0;
      this.loading = true;
      this.listen = false;

      const params = this.searchParams();

      let shouldEnsureRestore = false;

      let loadNext = false;
      const request = Symbol();
      this.resultsRequest = request;

      Album.search(params)
        .then((resp) => {
          if (this.resultsRequest !== request) {
            return;
          }

          // Hide search toolbar expansion panel when matching albums were found.
          if (this.offset === 0 && resp.count > 0) {
            this.hideExpansionPanel();
          }

          this.results = resp.models;

          this.scrollDisabled = resp.count < resp.limit;

          const nextOffset = resp.offset + resp.limit;
          this.setOffset(Number.isFinite(nextOffset) ? nextOffset : this.results.length);

          if (this.scrollDisabled) {
            if (!this.results.length) {
              this.$notify.warn(this.$gettext("No albums found"));
            } else if (this.results.length === 1) {
              this.$notify.info(this.$gettext("One album found"));
            } else {
              this.$notify.info(this.$gettext("%{n} albums found", { n: this.results.length }));
            }
          } else {
            loadNext = true;
          }

          if (restoring) {
            this.restorePending = Math.max(0, this.restoreTargetCount - this.results.length);
            this.restoring = this.restorePending > 0;
            shouldEnsureRestore = this.restoring && !this.scrollDisabled;

            if (!this.restoring) {
              this.finishRestore();
            }
          } else {
            this.finishRestore();
          }

          this.$nextTick(() => {
            if (this.resultsRequest === request) {
              this.persistRestoreState();
            }
          });
        })
        .catch(() => {
          if (this.resultsRequest !== request) {
            return;
          }

          this.reset();
        })
        .finally(() => {
          if (this.resultsRequest !== request) {
            return;
          }

          this.dirty = false;
          this.loading = false;
          this.listen = true;

          if (shouldEnsureRestore) {
            this.ensureRestoreTarget();
          } else if (loadNext) {
            this.loadMoreIfShort(request);
          }
        });
    },
    refresh(props) {
      this.updateSettings(props);

      // Do not refresh results if the view is already loading
      // or should not be listening for events.
      if (this.loading || !this.listen) {
        return;
      }

      this.resetRestoreState();

      // Make sure enough results are loaded to maintain the scroll position.
      if (this.page > 2) {
        this.page = this.page - 1;
      } else {
        this.page = 1;
      }

      // Flag results as dirty to force a refresh.
      this.dirty = true;

      // Enable infinite scrolling if it was disabled.
      this.scrollDisabled = false;

      this.loadMore();
    },
    create() {
      // Use month and year as default title.
      let title = DateTime.local().toFormat("LLLL yyyy");

      // Add suffix if the album title already exists.
      if (this.results.findIndex((a) => a.Title.startsWith(title)) !== -1) {
        const re = new RegExp(`${title} \\((\\d?)\\)`, "i");
        let i = 1;
        this.results.forEach((a) => {
          const found = a.Title.match(re);
          if (found && found.length > 0 && found[1]) {
            const n = parseInt(found[1]);
            if (n > i) {
              i = n;
            }
          }
        });

        title = `${title} (${i + 1})`;
      }

      const album = new Album({ Title: title, Favorite: false });

      album.save().then(() => this.$notify.success(this.$gettext("Album created")));
    },
    onSave(album) {
      album.update().then(() => this.$notify.success(this.$gettext("Changes successfully saved")));
    },
    addSelection(uid) {
      const pos = this.selection.indexOf(uid);

      if (pos === -1) {
        if (this.selection.length >= MaxItems) {
          $notify.warn(this.$gettext("Can't select more items"));
          return;
        }

        this.selection.push(uid);
        this.lastId = uid;
      }
    },
    toggleSelection(uid) {
      const pos = this.selection.indexOf(uid);

      if (pos !== -1) {
        this.selection.splice(pos, 1);
        this.lastId = "";
      } else {
        if (this.selection.length >= MaxItems) {
          $notify.warn(this.$gettext("Can't select more items"));
          return;
        }

        this.selection.push(uid);
        this.lastId = uid;
      }
    },
    removeSelection(uid) {
      const pos = this.selection.indexOf(uid);

      if (pos !== -1) {
        this.selection.splice(pos, 1);
        this.lastId = "";
      }
    },
    clearSelection() {
      this.selection.splice(0, this.selection.length);
      this.lastId = "";
    },
    // refetchResults reloads the affected albums through the scoped
    // search API and patches the loaded results in place, so a single
    // edit costs one uid-filtered query instead of re-running the full
    // album query. Larger batches fall back to the dirty flag and are
    // refetched lazily on the next return-to-view.
    refetchResults(uids) {
      const affected = uids.filter((uid) => this.results.some((m) => m.UID === uid));

      if (affected.length === 0) {
        return;
      }

      if (affected.length > maxLiveRefetch) {
        this.dirty = true;
        return;
      }

      Album.search({ uid: affected.join("|"), count: affected.length })
        .then((resp) => {
          const found = new Set();

          resp.models.forEach((values) => {
            found.add(values.UID);

            const model = this.results.find((m) => m.UID === values.UID);

            if (model) {
              for (let key in values) {
                if (key !== "UID" && values.hasOwnProperty(key) && values[key] != null && typeof values[key] !== "object") {
                  model[key] = values[key];
                }
              }
            }
          });

          // Rows the scoped search no longer returns are not visible to
          // this session anymore — drop them like a full refresh would.
          affected
            .filter((uid) => !found.has(uid))
            .forEach((uid) => {
              const index = this.results.findIndex((m) => m.UID === uid);

              if (index >= 0) {
                this.results.splice(index, 1);
              }

              this.removeSelection(uid);
            });
        })
        .catch(() => {
          this.dirty = true;
        });
    },
    // insertCreated fetches newly created albums with a uid-filtered
    // query and prepends those that match the current view type.
    insertCreated(uids) {
      if (uids.length === 0 || uids.length > maxLiveRefetch) {
        return;
      }

      Album.search({ uid: uids.join("|"), count: uids.length, type: this.staticFilter.type })
        .then((resp) => {
          resp.models.forEach((m) => {
            if (!this.results.some((existing) => existing.UID === m.UID)) {
              this.results.unshift(m);
            }
          });
        })
        .catch(() => {});
    },
    onUpdate(ev, data) {
      if (!this.listen) {
        console.log("albums.onUpdate currently not listening", ev, data);
        return;
      } else if (!data || !data.entities || !Array.isArray(data.entities)) {
        console.log("albums.onUpdate received empty data", ev, data);
        return;
      }

      const type = ev.split(".")[1];

      switch (type) {
        case ACTION_UPDATED:
          // albums.updated is a lightweight UID-only signal that carries
          // no entity fields; affected albums are reloaded through the
          // scoped search API and patched in place.
          this.refetchResults(data.entities);

          break;
        case ACTION_DELETED:
          this.dirty = true;

          for (let i = 0; i < data.entities.length; i++) {
            const uid = data.entities[i];
            const index = this.results.findIndex((m) => m.UID === uid);

            if (index >= 0) {
              this.results.splice(index, 1);
            }

            this.removeSelection(uid);
          }

          break;
        case ACTION_CREATED:
          // albums.created carries only UIDs; fetch the new albums with a
          // uid-filtered query and insert those matching the current view,
          // so creation costs one small request instead of re-running the
          // full album query.
          this.dirty = true;
          this.insertCreated(data.entities);

          break;
        default:
          console.warn("unexpected event type", ev);
      }
    },
  },
};
</script>
