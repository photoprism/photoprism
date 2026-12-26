<template>
  <v-form
    ref="form"
    validate-on="invalid-input"
    autocomplete="off"
    class="p-photo-toolbar p-album-toolbar"
    :class="{ 'album-navigation--cover': !compact }"
    :style="toolbarStyle"
    accept-charset="UTF-8"
    @pointerdown="onSearchPointerDown"
    @focusin="onSearchFocusIn"
    @focusout="onSearchFocusOut"
    @submit.prevent="submitSearch"
  >
    <v-toolbar
      ref="toolbar"
      flat
      :class="{ 'album-toolbar--cover': !compact }"
      :density="$vuetify.display.smAndDown ? 'compact' : 'default'"
      class="page-toolbar"
    >
      <v-btn
        v-if="canSearch && searchOpen"
        :to="{ name: collectionRoute }"
        :icon="$isRtl ? 'mdi-arrow-right' : 'mdi-arrow-left'"
        density="comfortable"
        variant="plain"
        rounded="pill"
        :title="T(collectionTitle)"
        :aria-label="T(collectionTitle)"
        class="action-album-back"
      ></v-btn>
      <v-text-field
        v-if="canSearch && searchOpen"
        ref="search"
        v-model="searchText"
        :placeholder="$gettext('Search')"
        :aria-label="$gettext('Search')"
        prepend-inner-icon="mdi-magnify"
        clearable
        hide-details
        single-line
        rounded="pill"
        variant="solo"
        bg-color="bg-transparent"
        color="surface-variant"
        flat
        autocorrect="off"
        autocapitalize="none"
        enterkeyhint="search"
        :density="$vuetify.display.smAndDown ? 'compact' : 'comfortable'"
        class="input-search background-inherit elevation-0 album-search-field"
        @click:clear="clearSearch"
        @keydown.esc.stop.prevent="closeSearch"
      >
        <template #append-inner>
          <p-sort-menu :options="sorting" :model-value="currentSort.order" :list-class="menuClass" @update:model-value="updateSort"></p-sort-menu>
        </template>
      </v-text-field>
      <v-toolbar-title v-else :title="compact ? album.Title : undefined" class="page__title" :class="{ 'ms-0': !compact || narrowBreadcrumb }">
        <span ref="breadcrumb" class="album-breadcrumb">
          <span v-if="compact" ref="breadcrumbLabel" class="album-breadcrumb-measure" aria-hidden="true">
            {{ T(collectionTitle) }}<v-icon size="small">{{ navIcon }}</v-icon><bdi>{{ $util.balanceBidi(album.Title) }}</bdi>
          </span>
          <v-btn
            v-if="!compact || narrowBreadcrumb"
            :to="{ name: collectionRoute }"
            density="comfortable"
            variant="plain"
            rounded="pill"
            :title="compact ? T(collectionTitle) : undefined"
            :aria-label="T(collectionTitle)"
            class="album-back-link album-back-btn text-none"
            :class="{ 'album-back-btn--icon': compact }"
          >
            <v-icon>{{ $isRtl ? 'mdi-arrow-right' : 'mdi-arrow-left' }}</v-icon>
            <bdi v-if="!compact">{{ T(collectionTitle) }}</bdi>
          </v-btn>
          <router-link v-else :to="{ name: collectionRoute }" class="album-back-link" :aria-label="T(collectionTitle)">
            <bdi>{{ T(collectionTitle) }}</bdi>
          </router-link>
          <v-icon v-if="compact && !narrowBreadcrumb" size="small" aria-hidden="true">{{ navIcon }}</v-icon>
          <bdi v-if="compact" class="album-breadcrumb-title">{{ $util.balanceBidi(album.Title) }}</bdi>
        </span>
      </v-toolbar-title>

      <div class="album-toolbar-actions">
        <v-btn
          v-if="canSearch && !searchOpen"
          icon="mdi-magnify"
          variant="plain"
          rounded="pill"
          :title="$gettext('Search')"
          :aria-label="$gettext('Search')"
          class="action-album-search"
          @click="openSearch"
        ></v-btn>
        <p-sort-menu v-if="!searchOpen" :options="sorting" :model-value="currentSort.order" :list-class="menuClass" @update:model-value="updateSort"></p-sort-menu>

        <p-view-toggle :model-value="settings.view" :list-view="!!listView" :list-class="menuClass" :border="false" menu @update:model-value="setView"></p-view-toggle>

        <p-action-menu :items="menuActions" :list-class="menuClass"></p-action-menu>
      </div>
    </v-toolbar>

    <p-share-dialog :visible="dialog.share" :model="album" @upload="webdavUpload" @close="dialog.share = false"></p-share-dialog>
    <p-service-upload
      :visible="dialog.upload"
      :items="{ albums: album.getId() }"
      :model="album"
      @close="dialog.upload = false"
      @confirm="dialog.upload = false"
    ></p-service-upload>
    <p-album-edit-dialog :visible="dialog.edit" :album="album" @close="dialog.edit = false"></p-album-edit-dialog>
    <p-confirm-dialog
      :visible="dialog.delete"
      :text="$gettext('Are you sure you want to delete this album?')"
      :action="$gettext('Delete')"
      icon="mdi-delete-outline"
      @close="dialog.delete = false"
      @confirm="onDeleteConfirm"
    ></p-confirm-dialog>
  </v-form>
</template>
<script>
import $notify from "common/notify";
import download from "common/download";
import { T } from "common/gettext";
import $api from "common/api";
import { $session } from "app/session";
import { albumPhotoSort } from "common/album-view";
import { albumPhotoOptions, sortParams } from "common/sort";

import PActionMenu from "component/action/menu.vue";
import PConfirmDialog from "component/confirm/dialog.vue";
import PSortMenu from "component/sort/menu.vue";
import PViewToggle from "component/view/toggle.vue";

// searchScrollDistance is how far a touch must move outside the toolbar to count as scrolling, in pixels.
const searchScrollDistance = 12;

export default {
  name: "PAlbumToolbar",
  components: {
    PActionMenu,
    PConfirmDialog,
    PSortMenu,
    PViewToggle,
  },
  props: {
    compact: { type: Boolean, default: true },
    collapseProgress: { type: Number, default: 1 },
    coverStyle: { type: Object, default: () => ({}) },
    album: {
      type: Object,
      default: () => {},
    },
    filter: {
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
  },
  data() {
    const settings = this.$config.getSettings();
    const features = settings.features;
    return {
      searchOpen: false,
      searchTouch: false,
      narrowBreadcrumb: false,
      searchText: this.filter.q || "",
      expanded: false,
      canUpload: this.$config.allow("files", "upload") && features.upload,
      canDownload: this.$config.allow("albums", "download") && features.download && !settings?.albums?.download?.disabled,
      canShare: this.$config.allow("albums", "share") && features.share,
      canManage: this.$config.allow("albums", "manage"),
      canDelete: this.$config.allow("albums", "delete"),
      experimental: this.$config.get("experimental"),
      isFullScreen: !!document.fullscreenElement,
      categories: this.$config.albumCategories(),
      collectionTitle: this.$route.meta?.collectionTitle ? this.$route.meta.collectionTitle : this.$gettext("Albums"),
      collectionRoute: this.$route.meta?.collectionRoute ? this.$route.meta.collectionRoute : "albums",
      navIcon: this.$isRtl ? "mdi-chevron-left" : "mdi-chevron-right",
      listView: this.$config.getSettings()?.search?.listView,
      dialog: {
        share: false,
        upload: false,
        edit: false,
        delete: false,
      },
    };
  },
  computed: {
    // toolbarStyle keeps controls readable as the cover moves behind them.
    toolbarStyle() {
      const style = {
        ...this.coverStyle,
        "--album-toolbar-opacity": this.collapseProgress,
      };
      if (this.collapseProgress > 0 && this.collapseProgress < 1) {
        const shade = Number(style["--album-toolbar-shade"]);
        style["--album-toolbar-shade"] = String(Number.isFinite(shade) ? Math.max(0.54, shade) : 0.54);
      }
      return style;
    },
    // canSearch reports whether the current session can use album search controls.
    canSearch() {
      return $session.getUser()?.Role !== "visitor" && this.$config.allow("photos", "search");
    },
    // menuClass returns the list class of the toolbar menus, which are translucent over the cover.
    menuClass() {
      return this.compact ? "" : "album-overlay-menu";
    },
    // sorting returns the photo sort options that albums can also save as their order.
    sorting() {
      return albumPhotoOptions();
    },
    // currentSort reads the URL override without modifying the album.
    currentSort() {
      return albumPhotoSort(this.$route.query, this.album.Order);
    },
  },
  watch: {
    // canSearch closes the field when the session can no longer search.
    canSearch(allowed) {
      this.searchOpen = allowed && !!this.filter.q;
    },
    // compact measures the breadcrumb when the album title enters the toolbar.
    compact: { flush: "post", handler: "measureBreadcrumb" },
    // searchOpen measures the breadcrumb after returning from the search input.
    searchOpen: { flush: "post", handler: "measureBreadcrumb" },
    // album.Title measures changed breadcrumbs after an album edit.
    "album.Title": { flush: "post", handler: "measureBreadcrumb" },
    // filter.q restores the submitted text after history navigation.
    "filter.q"(value) {
      this.searchText = value || "";
      this.searchOpen = this.canSearch && (!!value || this.searchOpen);
    },
    // album.UID resets the search presentation when another album is opened.
    "album.UID"() {
      this.searchOpen = this.canSearch && !!this.filter.q;
      this.searchText = this.filter.q || "";
    },
  },
  // created restores the submitted query for users with search controls.
  created() {
    this.searchOpen = this.canSearch && !!this.filter.q;
  },
  // mounted observes the toolbar width for the compact breadcrumb.
  mounted() {
    if (typeof ResizeObserver === "undefined" || !this.$refs.toolbar?.$el) {
      return;
    }
    this.breadcrumbObserver = new ResizeObserver(this.measureBreadcrumb);
    this.breadcrumbObserver.observe(this.$refs.toolbar.$el);
    this.measureBreadcrumb();
  },
  // beforeUnmount disconnects the toolbar observer and the scroll gesture listeners.
  beforeUnmount() {
    this.breadcrumbObserver?.disconnect();
    this.unwatchSearchScroll();
  },
  methods: {
    // measureBreadcrumb chooses the back link layout by its available width.
    measureBreadcrumb() {
      const { breadcrumb, breadcrumbLabel } = this.$refs;
      if (breadcrumb && breadcrumbLabel) {
        this.narrowBreadcrumb = breadcrumbLabel.scrollWidth > breadcrumb.clientWidth;
      }
    },
    // openSearch exposes the album query field and gives it keyboard focus.
    openSearch() {
      this.searchOpen = true;
      this.$nextTick(() => this.$refs.search?.focus());
    },
    // submitSearch commits the draft without disturbing the selected order.
    // On touch devices, it also closes the keyboard so that the results scroll below a sticky toolbar.
    submitSearch() {
      this.updateQuery({ q: this.searchText || "" });
      if (this.searchTouch) {
        this.blurSearch();
      }
    },
    // applySearchDraft submits the draft if it differs from the active query.
    applySearchDraft() {
      if ((this.searchText || "") !== (this.filter.q || "")) {
        this.updateQuery({ q: this.searchText || "" });
      }
    },
    // blurSearch removes the focus from the search field, which closes the on-screen keyboard.
    blurSearch() {
      this.$refs.search?.blur?.();
    },
    // onSearchPointerDown records whether the search controls are used by touch.
    onSearchPointerDown(event) {
      this.searchTouch = event.pointerType === "touch";
    },
    // onSearchFocusIn watches for scroll gestures while the field has focus on a touch device.
    onSearchFocusIn(event) {
      if (this.searchTouch && event.target.closest(".album-search-field")) {
        this.watchSearchScroll();
      }
    },
    // watchSearchScroll listens for touch gestures outside the toolbar.
    watchSearchScroll() {
      if (this.searchScrollWatched) {
        return;
      }
      this.searchScrollWatched = true;
      this.searchScrollStart = null;
      document.addEventListener("touchstart", this.onSearchTouchStart, { capture: true, passive: true });
      document.addEventListener("touchmove", this.onSearchTouchMove, { capture: true, passive: true });
    },
    // unwatchSearchScroll removes the touch gesture listeners.
    unwatchSearchScroll() {
      if (!this.searchScrollWatched) {
        return;
      }
      this.searchScrollWatched = false;
      this.searchScrollStart = null;
      document.removeEventListener("touchstart", this.onSearchTouchStart, { capture: true });
      document.removeEventListener("touchmove", this.onSearchTouchMove, { capture: true });
    },
    // onSearchTouchStart remembers where a touch outside the toolbar begins.
    onSearchTouchStart(event) {
      const touch = event.touches?.[0];
      this.searchScrollStart = touch && !this.$el?.contains(event.target) ? { x: touch.clientX, y: touch.clientY } : null;
    },
    // onSearchTouchMove closes the keyboard once a touch outside the toolbar moves far enough to scroll.
    // The toolbar sticks to the layout viewport, which an open keyboard lets scroll out of view.
    onSearchTouchMove(event) {
      const start = this.searchScrollStart;
      const touch = event.touches?.[0];
      if (!start || !touch) {
        return;
      }
      if (Math.max(Math.abs(touch.clientX - start.x), Math.abs(touch.clientY - start.y)) > searchScrollDistance) {
        this.searchScrollStart = null;
        this.blurSearch();
      }
    },
    // clearSearch removes the submitted query and keeps the field available.
    clearSearch() {
      this.searchText = "";
      this.updateQuery({ q: "" });
    },
    // onSearchFocusOut dismisses the draft when focus leaves the search controls, or applies it on touch devices,
    // where closing the keyboard (e.g. with the iOS checkmark) moves the focus away.
    // The sort menu inside the field renders its list outside of it, so moving focus there keeps the field open,
    // as does the back button, which would otherwise disappear before it is clicked.
    onSearchFocusOut(event) {
      const field = event.target.closest(".album-search-field");
      if (!field || field.contains(event.relatedTarget)) {
        return;
      }
      this.unwatchSearchScroll();
      if (!event.relatedTarget?.closest?.(".p-sort-menu__list, .action-album-back")) {
        if (this.searchTouch) {
          this.applySearchDraft();
        }
        this.closeSearch();
      }
    },
    // closeSearch restores the submitted query and closes the field when no query is active.
    closeSearch() {
      this.unwatchSearchScroll();
      this.searchText = this.filter.q || "";
      this.searchOpen = this.canSearch && !!this.filter.q;
    },
    // updateSort stores the temporary order in the URL while preserving submitted search.
    updateSort(order) {
      this.$router.replace({ query: sortParams({ ...this.$route.query, order }) });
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
          name: "edit",
          icon: "mdi-pencil",
          text: this.$gettext("Edit"),
          visible: this.canManage,
          click: () => {
            this.dialog.edit = true;
          },
        },
        {
          name: "share",
          icon: "mdi-share-variant",
          text: this.$gettext("Share"),
          class: "action-share",
          visible: this.canShare,
          click: () => {
            this.dialog.share = true;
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
        {
          name: "download",
          icon: "mdi-download",
          text: this.$gettext("Download"),
          visible: this.canDownload,
          click: () => {
            this.download();
          },
        },
        {
          name: "delete",
          color: "danger",
          icon: "mdi-delete-outline",
          text: this.$gettext("Delete Album"),
          visible: this.canDelete && ["album", "moment", "state"].includes(this.album.Type),
          click: () => {
            this.dialog.delete = true;
          },
        },
      ];
    },
    T() {
      return T.apply(this, arguments);
    },
    webdavUpload() {
      this.dialog.share = false;
      this.dialog.upload = true;
    },
    showUpload() {
      // Pre-select manually managed albums in upload dialog.
      if (this.album.Type === "album") {
        this.$event.publish("dialog.upload", { albums: [this.album] });
      } else {
        this.$event.publish("dialog.upload", { albums: [] });
      }
    },
    onUpdate(v) {
      this.updateQuery(v);
    },
    // setView updates the presentation and URL without losing search or ordering.
    setView(name) {
      if (name) {
        if (name === "list" && !this.listView) {
          name = "mosaic";
        }

        this.refresh({ view: name });
        this.$router.replace({ query: { ...this.$route.query, view: name } });
      }
    },
    download() {
      this.onDownload(`${this.$config.apiUri}/albums/${this.album.UID}/dl?t=${this.$config.downloadToken}`);
    },
    onDownload(path) {
      $notify.success(this.$gettext("Downloading…"));

      download(path, "album.zip");
    },
    onDeleteConfirm() {
      $api.delete(`albums/${this.album.UID}`).catch(() => {
        $notify.error(this.$gettext("Unable to delete"));
      });
      this.dialog.delete = false;
    },
  },
};
</script>
