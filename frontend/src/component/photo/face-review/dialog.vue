<template>
  <section ref="review" class="face-review" :class="{ 'has-selection': selected.size }">
    <p-photo-face-review-filters :model-value="criteria" @update:model-value="changeCriteria">
      <template v-if="!cluster" #person>
        <v-autocomplete
          :model-value="subject"
          :items="filters"
          :label="$gettext('Current Person')"
          :loading="loadingPeople"
          item-title="Name"
          item-value="UID"
          class="input-search input-person"
          prepend-inner-icon="mdi-account-search"
          density="compact"
          hide-details
          clearable
          @update:model-value="changeSubject"
        ></v-autocomplete>
      </template>
      <template #queue><slot name="queue"></slot></template>
      <v-select
        :model-value="size"
        :items="[25, 50, 100, 200]"
        :label="$gettext('Per Page')"
        class="input-size"
        density="compact"
        hide-details
        @update:model-value="changeSize"
      ></v-select>
      <v-btn icon="mdi-refresh" :aria-label="$gettext('Refresh')" :title="$gettext('Refresh')" variant="text" :disabled="loading" @click="refresh"></v-btn>
      <v-spacer></v-spacer>
      <span v-if="total" class="text-body-2" aria-live="polite">{{ offset + 1 }}–{{ Math.min(total, offset + size) }} / {{ total }}</span>
      <v-pagination
        v-if="pages > 1"
        :model-value="page"
        :disabled="refilling"
        :length="pages"
        :total-visible="5"
        density="compact"
        class="face-pages"
        @update:model-value="changePage"
      ></v-pagination>
    </p-photo-face-review-filters>

    <v-alert v-if="peopleError || loadError" type="error" variant="tonal" class="my-2">
      {{ loadError ? $gettext("Could not load faces") : $gettext("Could not load people") }}
      <v-btn variant="text" :disabled="loading" @click="reload">{{ $gettext("Retry") }}</v-btn>
    </v-alert>
    <v-progress-linear :active="loading" indeterminate color="highlight" height="3"></v-progress-linear>
    <div v-if="markers.length" class="review-selection">
      <v-btn
        variant="text"
        class="action-select-page"
        :prepend-icon="allSelected ? 'mdi-checkbox-marked' : 'mdi-checkbox-blank-outline'"
        :aria-pressed="allSelected"
        :disabled="pageOverLimit"
        @click="togglePage"
      >
        {{ $gettext("Select Page") }}
      </v-btn>
      <span class="text-body-2">{{ hint }}</span>
    </div>
    <v-alert v-else-if="!loading && !loadError" icon="mdi-account-search" variant="tonal" class="my-3">
      {{ $gettext("No faces found") }}
    </v-alert>

    <div class="review-grid" :aria-busy="loading">
      <div v-for="face in markers" :key="face.UID" class="face-tile" :data-uid="face.UID" :class="{ picked: selected.has(face.UID) }">
        <button
          type="button"
          class="face-toggle"
          :disabled="!canToggle(face)"
          :aria-label="faceLabel(face)"
          :title="face.FileName"
          :aria-pressed="selected.has(face.UID)"
          @click="toggle(face, $event.shiftKey)"
        >
          <img :src="thumb(face)" alt="" loading="lazy" decoding="async" draggable="false" />
          <v-icon class="face-check" size="22">{{ selected.has(face.UID) ? "mdi-checkbox-marked" : "mdi-checkbox-blank-outline" }}</v-icon>
          <span class="face-name text-truncate">
            <bdi>{{ face.Name || $gettext("Unidentified") }}</bdi>
            <small v-if="detail(face)" class="d-block text-truncate">{{ detail(face) }}</small>
          </span>
        </button>
        <button
          type="button"
          class="face-expand"
          :title="$gettext('View Photo')"
          :aria-label="$gettext('View Photo')"
          @click="showPhoto(face.UID)"
        >
          <v-icon size="20">mdi-image-search-outline</v-icon>
        </button>
      </div>
    </div>
    <v-pagination
      v-if="pages > 1"
      :model-value="page"
      :disabled="refilling"
      :length="pages"
      :total-visible="5"
      class="mt-3"
      density="compact"
      @update:model-value="changePage"
    ></v-pagination>

    <div v-if="visible && selected.size" class="review-actions elevation-8">
      <div class="review-count">
        <strong aria-live="polite">{{ selectionText }}</strong>
        <v-btn icon="mdi-close" density="compact" variant="text" :aria-label="$gettext('Clear Selection')" :title="$gettext('Clear Selection')" @click="clear"></v-btn>
      </div>
      <div class="review-buttons">
        <v-btn v-if="!cluster" variant="tonal" class="action-reject" :disabled="!samePerson" :title="rejectLabel" @click="ask('reject')">
          {{ rejectLabel }}
        </v-btn>
        <v-btn variant="flat" color="highlight" class="action-assign" :disabled="!people.length" @click="ask('assign')">
          {{ $gettext("Assign Person") }}
        </v-btn>
        <v-btn variant="tonal" color="error" class="action-invalid" @click="ask('invalid')">
          {{ $gettext("Not a Face") }}
        </v-btn>
      </div>
      <span v-if="pageOverLimit" class="text-caption review-advice">{{ hint }}</span>
    </div>

    <v-dialog
      ref="dialog"
      :model-value="!!panel"
      :max-width="preview ? 1080 : 480"
      class="p-dialog p-face-review-dialog"
      persistent
      @after-enter="afterEnter"
      @after-leave="afterLeave"
      @keydown.esc.exact="close"
      @keyup.left.exact="step(-1)"
      @keyup.right.exact="step(1)"
    >
      <v-card v-if="preview">
        <v-toolbar color="navigation" density="compact">
          <v-toolbar-title>
            <bdi>{{ preview.Name || $gettext("Unidentified") }}</bdi>
            <span v-if="preview.FileName" class="text-caption ms-3"><bdi>{{ preview.FileName }}</bdi></span>
          </v-toolbar-title>
          <v-btn icon="mdi-close" :aria-label="$gettext('Close')" @click="close"></v-btn>
        </v-toolbar>
        <div class="face-photo">
          <div :key="preview.UID" class="face-frame">
            <img :src="photoUrl(preview)" :alt="$gettext('View Photo')" />
            <span class="face-outline" :style="outline"></span>
          </div>
        </div>
        <v-card-actions class="justify-space-between">
          <v-btn icon="mdi-chevron-left" :aria-label="$gettext('Previous')" :disabled="index === 0" @click="step(-1)"></v-btn>
          <v-btn variant="flat" color="highlight" :disabled="!canToggle(preview)" @click="toggle(preview)">
            {{ selected.has(preview.UID) ? $gettext("Deselect Face") : $gettext("Select Face") }}
          </v-btn>
          <v-btn icon="mdi-chevron-right" :aria-label="$gettext('Next')" :disabled="index === markers.length - 1" @click="step(1)"></v-btn>
        </v-card-actions>
      </v-card>
      <v-card v-else-if="panel">
        <v-card-title class="text-wrap">{{ panelTitle }}</v-card-title>
        <v-card-text>
          <div class="mb-3">{{ selectionText }} · {{ $gettext("Photos") }} {{ selectedPhotoCount }}</div>
          <div class="review-sample">
            <img v-for="face in sample" :key="face.UID" :src="thumb(face)" :alt="face.Name" />
            <span v-if="selected.size > sample.length">+{{ selected.size - sample.length }}</span>
          </div>
          <v-autocomplete
            v-if="panel === 'assign'"
            v-model="target"
            v-model:menu="targetMenu"
            :label="$gettext('Choose a Person')"
            :items="people"
            :disabled="submitting"
            item-title="Name"
            item-value="UID"
            prepend-inner-icon="mdi-account"
            class="input-target mt-4"
            clearable
            hide-details
          ></v-autocomplete>
          <div v-else-if="panel === 'reject'">{{ $gettext("The selected faces will no longer be identified as %{name}.", { name: $util.isolate(samePerson) }) }}</div>
          <div v-else>{{ $gettext("The selected faces will be marked as false detections.") }}</div>
          <v-alert v-if="submitError" type="error" variant="tonal" class="mt-3">{{ $gettext("Could not queue changes") }}</v-alert>
        </v-card-text>
        <v-card-actions class="action-buttons">
          <v-btn variant="flat" color="button" :disabled="submitting" @click="close">{{ $gettext("Cancel") }}</v-btn>
          <v-btn variant="flat" class="action-confirm" color="highlight" :disabled="!canSubmit" :loading="submitting" @click="submit">
            {{ $gettext("Queue Changes") }}
          </v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </section>
</template>

<script>
import $api from "common/api";
import PPhotoFaceReviewFilters from "./filters.vue";
import typeaheadCache from "common/typeahead-cache";

const maxSelection = 1000;
const previewPath = "face-review/preview";

export default {
  name: "PPhotoFaceReviewDialog",
  components: { PPhotoFaceReviewFilters },
  props: {
    visible: { type: Boolean, default: true },
    cluster: { type: String, default: "" },
    skipped: { type: String, default: "" },
    photos: { type: Array, default: () => [] },
    pending: { type: Array, default: () => [] },
    exclude: { type: String, default: "" },
    refreshKey: { type: [String, Number], default: 0 },
  },
  emits: ["queued", "reset-exclusions"],
  data() {
    return {
      markers: [],
      selected: new Map(),
      people: [],
      subject: "",
      criteria: {},
      total: 0,
      page: 1,
      size: 100,
      loading: false,
      loadingPeople: false,
      loadError: false,
      peopleError: false,
      submitting: false,
      submitError: false,
      deferred: false,
      refilling: false,
      request: null,
      panel: "",
      target: null,
      targetMenu: false,
      previewUID: "",
      anchor: "",
    };
  },
  computed: {
    scope() {
      return this.photos.join(",");
    },
    pages() {
      return Math.ceil(this.total / this.size);
    },
    offset() {
      return (this.page - 1) * this.size;
    },
    filters() {
      return [{ UID: "", Name: this.$gettext("All Faces") }, { UID: "unknown", Name: this.$gettext("Unidentified") }, ...this.people];
    },
    pendingUIDs() {
      return new Set(this.pending);
    },
    allSelected() {
      return this.markers.length > 0 && this.markers.every((face) => this.selected.has(face.UID));
    },
    pageOverLimit() {
      return this.selected.size + this.markers.filter((face) => !this.selected.has(face.UID)).length > maxSelection;
    },
    selectionText() {
      return this.$gettext("%{n} selected", { n: this.selected.size });
    },
    sample() {
      return [...this.selected.values()].slice(0, 6);
    },
    selectedPhotoCount() {
      return new Set([...this.selected.values()].map((face) => face.PhotoUID)).size;
    },
    samePerson() {
      const first = this.sample[0];
      if (!first?.Name) {
        return "";
      }
      for (const face of this.selected.values()) {
        if (face.SubjUID !== first.SubjUID || face.Name !== first.Name) {
          return "";
        }
      }
      return first.Name;
    },
    rejectLabel() {
      return this.samePerson ? this.$gettext("Not %{name}", { name: this.$util.isolate(this.samePerson) }) : this.$gettext("Not This Person");
    },
    hint() {
      if (this.pageOverLimit) {
        return this.$gettext("Select up to 1,000 faces at a time.");
      }
      if (!this.cluster && this.selected.size && !this.samePerson) {
        return this.$gettext("Select faces with the same name to reject a match.");
      }
      return this.$gettext("Select the faces you want to correct.");
    },
    panelTitle() {
      if (this.panel === "reject") {
        return this.rejectLabel;
      }
      return this.panel === "assign" ? this.$gettext("Assign Person") : this.$gettext("Not a Face");
    },
    canSubmit() {
      if (!this.selected.size || this.submitting || this.selected.size > maxSelection) {
        return false;
      }
      switch (this.panel) {
        case "assign":
          return this.people.some((p) => p.UID === this.target);
        case "reject":
          return !!this.samePerson;
        case "invalid":
          return true;
        default:
          return false;
      }
    },
    // Keep the preview on the same face when earlier tiles leave the grid.
    index() {
      return this.markers.findIndex((face) => face.UID === this.previewUID);
    },
    preview() {
      return this.panel === "preview" ? this.markers[this.index] : null;
    },
    outline() {
      if (!this.preview) {
        return {};
      }
      const { X, Y, W, H } = this.preview;
      return { left: X * 100 + "%", top: Y * 100 + "%", width: W * 100 + "%", height: H * 100 + "%" };
    },
  },
  watch: {
    visible: {
      immediate: true,
      handler(on) {
        if (on) {
          this.reload();
        } else {
          this.request?.abort();
          this.panel = "";
        }
      },
    },
    scope() {
      this.subject = "";
      this.page = 1;
      this.panel = "";
      this.selected.clear();
      this.load();
    },
    // Pending faces can be selected on a different page or in another tab.
    pendingUIDs(uids) {
      this.hideQueued(uids);
      for (const uid of this.selected.keys()) {
        if (!uids.has(uid)) {
          continue;
        }
        this.selected.delete(uid);
        if (!this.submitting && this.panel !== "preview") {
          this.panel = "";
        }
      }
    },
    refreshKey() {
      // Never move a grid of faces while a user is checking or comparing them.
      this.deferred = true;
      this.refreshWhenReady();
    },
    "selected.size"() {
      this.refreshWhenReady();
    },
  },
  beforeUnmount() {
    this.request?.abort();
    if (this.panel) {
      this.$view.leave(this);
    }
  },
  methods: {
    // Remove accepted faces from this page immediately. Only a fresh preview
    // can restore them after a failure or undo, never an old revision.
    hideQueued(uids) {
      if (!uids.size) {
        return;
      }
      if (this.panel === "preview" && uids.has(this.previewUID)) {
        this.panel = "";
      }
      const visible = this.markers.filter((face) => !uids.has(face.UID));
      if (visible.length === this.markers.length) {
        return;
      }
      this.total = Math.max(0, this.total - (this.markers.length - visible.length));
      this.markers = visible;
    },
    refreshWhenReady() {
      if (this.deferred && this.visible && !this.panel && !this.selected.size && !this.submitting) {
        this.load(true);
      }
    },
    // Revisit completed corrections only on an explicit refresh or a new filter.
    async refresh() {
      this.$emit("reset-exclusions");
      await this.$nextTick();
      this.reload();
    },
    reload() {
      this.load();
      this.loadPeople();
    },
    async loadPeople() {
      this.loadingPeople = true;
      this.peopleError = false;
      try {
        const people = await typeaheadCache.getPeople();
        this.people = people.filter((p) => p.UID && p.Name);
      } catch {
        this.peopleError = true;
      } finally {
        this.loadingPeople = false;
      }
    },
    async load(quiet = false) {
      if (!this.visible) {
        return;
      }
      this.request?.abort();
      const controller = new AbortController();
      this.request = controller;
      this.loading = true;
      this.deferred = false;
      this.loadError = false;
      this.anchor = "";
      if (!quiet) {
        this.refilling = false;
        this.markers = [];
      }
      const opts = { signal: controller.signal };
      try {
        const { photos, cluster, subject, size, offset, exclude, skipped, criteria } = this;
        const params = {
          ...criteria,
          ...(cluster ? { cluster } : { subject }),
          count: size,
          offset,
          ...(exclude && { exclude }),
          ...(skipped && { skipped }),
        };
        // Both scopes use the same filters. The existing selection API uses PascalCase.
        const response = photos.length
          ? await $api.post(previewPath, { Photos: photos, ...Object.fromEntries(Object.entries(params).map(([key, value]) => [key[0].toUpperCase() + key.slice(1), value])) }, opts)
          : await $api.get(previewPath, { ...opts, params });
        if (controller.signal.aborted) {
          return;
        }
        if (quiet && !this.refilling && (this.panel || this.selected.size)) {
          this.deferred = true;
          return;
        }
        this.total = response.data.Total;
        this.markers = response.data.Markers || [];
        this.refilling = false;
        this.hideQueued(this.pendingUIDs);
        if (this.page > Math.max(1, this.pages)) {
          this.page = Math.max(1, this.pages);
          return this.load();
        }
        // A previously checked marker may now describe a different person.
        // Never silently replace the revision the reviewer actually selected.
        for (const face of this.markers) {
          const checked = this.selected.get(face.UID);
          if (checked && checked.Revision !== face.Revision) {
            this.selected.delete(face.UID);
            this.panel = "";
          }
        }
      } catch {
        if (!controller.signal.aborted) {
          this.loadError = true;
        }
      } finally {
        if (this.request === controller) {
          this.loading = false;
          this.request = null;
        }
      }
    },
    // Wait for the parent to clear the previous filter's completed batches.
    async changeSubject(value) {
      if (this.subject !== (value || "")) {
        this.clear();
        this.subject = value || "";
        this.$emit("reset-exclusions");
        await this.$nextTick();
        this.changePage(1);
      }
    },
    changeCriteria(next) {
      // A new result set must not submit previously selected, now hidden faces.
      // Reordering the same results can safely retain their UID-based selection.
      if (["q", "type", "year", "favorite", "multiple"].some((key) => this.criteria[key] !== next[key])) {
        this.clear();
      }
      this.criteria = next;
      this.changePage(1);
    },
    changeSize(value) {
      this.size = value;
      this.changePage(1);
    },
    changePage(value) {
      if (this.refilling && value > this.page) {
        return;
      }
      this.page = value;
      this.$refs.review?.scrollIntoView?.({ block: "start" });
      this.load();
    },
    thumb(face) {
      return face.Thumb ? `${this.$config.contentUri}/t/${face.Thumb}/${this.$config.previewToken}/tile_160` : `${this.$config.contentUri}/svg/portrait`;
    },
    photoUrl(face) {
      return `${this.$config.contentUri}/t/${face.FileHash}/${this.$config.previewToken}/fit_1920`;
    },
    detail(face) {
      if (this.criteria.order === "face" && face.Size > 0) {
        return face.Size + " px";
      }
      if (this.criteria.order === "score" && face.Score > 0) {
        return this.$gettext("Confidence") + " " + face.Score;
      }
      if (this.criteria.order === "name" || this.criteria.q || this.criteria.multiple) {
        return face.FileName?.split("/").pop();
      }
      return "";
    },
    faceLabel(face) {
      const action = this.selected.has(face.UID) ? this.$gettext("Deselect Face") : this.$gettext("Select Face");
      return action + " · " + (face.Name || this.$gettext("Unidentified"));
    },
    canToggle(face) {
      return !this.pendingUIDs.has(face.UID) && (this.selected.size < maxSelection || this.selected.has(face.UID));
    },
    toggle(face, range = false) {
      if (!this.canToggle(face)) {
        return;
      }
      const start = this.markers.findIndex((f) => f.UID === this.anchor);
      const end = this.markers.indexOf(face);
      const faces = range && start >= 0 && end >= 0 ? this.markers.slice(Math.min(start, end), Math.max(start, end) + 1) : [face];
      this.setSelected(faces, !this.selected.has(face.UID));
      this.anchor = face.UID;
    },
    setSelected(faces, checked) {
      for (const face of faces) {
        if (!checked) {
          this.selected.delete(face.UID);
        } else if (this.canToggle(face)) {
          this.selected.set(face.UID, face);
        }
      }
    },
    clear() {
      this.selected.clear();
      this.anchor = "";
    },
    togglePage() {
      if (!this.pageOverLimit) {
        this.setSelected(this.markers, !this.allSelected);
        this.anchor = "";
      }
    },
    showPhoto(uid) {
      this.previewUID = uid;
      this.panel = "preview";
    },
    step(delta) {
      if (this.preview && this.markers[this.index + delta]) {
        this.previewUID = this.markers[this.index + delta].UID;
      }
    },
    ask(action) {
      this.target = null;
      this.submitError = false;
      this.panel = action;
    },
    close() {
      if (!this.submitting && !this.targetMenu) {
        this.panel = "";
      }
    },
    afterEnter() {
      this.$view.enter(this);
    },
    afterLeave() {
      this.$view.leave(this);
      this.refreshWhenReady();
    },
    async submit() {
      if (!this.canSubmit) {
        return;
      }
      this.submitting = true;
      this.submitError = false;
      const body = {
        Action: this.panel,
        Markers: [...this.selected.values()].map(({ UID, Revision }) => ({ UID, Revision })),
      };
      if (this.panel === "assign") {
        body.SubjUID = this.target;
      }
      try {
        const { data } = await $api.post("face-review/jobs", body);
        this.panel = "";
        this.clear();
        const more = this.page < this.pages;
        this.hideQueued(new Set(body.Markers.map((m) => m.UID)));
        // Excluding queued faces shifts later rows onto this page. Refill it
        // before advancing the offset, keeping any new selection by UID.
        if (more || (!this.markers.length && this.total)) {
          this.refilling = true;
          this.deferred = true;
        }
        this.$emit("queued", data);
      } catch {
        this.submitError = true;
      } finally {
        this.submitting = false;
      }
    },
  },
};
</script>

<style scoped>
.face-review {
  padding: 8px 14px 24px;
  scroll-margin-top: 70px;
}
.face-review.has-selection {
  padding-bottom: 152px;
}
.review-selection,
.review-count,
.review-actions,
.review-buttons,
.review-sample {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.input-size {
  flex: 0 0 114px;
}
.review-selection {
  margin: 4px 0 8px;
}
.review-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(132px, 1fr));
  gap: 8px;
}
.face-tile {
  position: relative;
  aspect-ratio: 1;
  min-width: 0;
  overflow: hidden;
  border-radius: 6px;
  color: white;
  background: rgb(var(--v-theme-surface-variant));
}
.face-tile.picked {
  outline: 3px solid rgb(var(--v-theme-highlight));
}
.face-toggle,
.face-expand {
  position: absolute;
  color: inherit;
}
.face-toggle {
  inset: 0;
  width: 100%;
  height: 100%;
}
.face-toggle:disabled {
  opacity: 0.55;
  cursor: default;
}
.face-toggle img {
  width: 100%;
  height: 100%;
  display: block;
  object-fit: cover;
}
.face-check,
.face-expand {
  position: absolute;
  top: 5px;
  border-radius: 6px;
  background-color: #0009;
  display: grid;
  place-items: center;
}
.face-tile .face-check {
  inset-inline-start: 5px;
  width: 28px;
  height: 28px;
}
.picked .face-check {
  color: rgb(var(--v-theme-on-highlight));
  background-color: rgb(var(--v-theme-highlight));
}
.face-expand {
  inset-inline-end: 5px;
  width: 32px;
  height: 32px;
}
.face-expand:hover {
  background-color: #000d;
}
.face-toggle:focus-visible,
.face-expand:focus-visible {
  outline: 3px solid white;
  outline-offset: -3px;
}
.face-name {
  position: absolute;
  inset-inline: 0;
  bottom: 0;
  padding: 18px 6px 5px;
  background: linear-gradient(transparent, #000d);
  font-weight: 500;
  font-size: 0.8125rem;
}
.review-actions {
  position: fixed;
  z-index: 11;
  bottom: max(10px, env(safe-area-inset-bottom));
  left: calc(var(--v-layout-left, 0px) + 10px);
  right: calc(var(--v-layout-right, 0px) + 10px);
  margin-inline: auto;
  width: fit-content;
  max-width: calc(100% - var(--v-layout-left, 0px) - var(--v-layout-right, 0px) - 20px);
  background: rgb(var(--v-theme-surface));
  color: rgb(var(--v-theme-on-surface));
  border-radius: 12px;
  padding: 10px 14px;
}
.review-count,
.review-actions,
.review-buttons {
  justify-content: center;
}
.review-buttons .action-reject {
  max-width: 230px;
}
.action-reject :deep(.v-btn__content) {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
}
.review-advice {
  flex-basis: 100%;
  text-align: center;
}
.review-sample {
  margin-bottom: 16px;
}
.review-sample img {
  width: 44px;
  height: 44px;
  border-radius: 6px;
  object-fit: cover;
}
.face-photo {
  display: grid;
  place-items: center;
  background: black;
}
.face-frame {
  position: relative;
  max-width: 100%;
}
.face-frame img {
  display: block;
  max-width: 100%;
  max-height: 65dvh;
}
.face-outline {
  position: absolute;
  border: 2px solid white;
  box-shadow: 0 0 0 2px #0009;
  border-radius: 5px;
}
@media (max-width: 600px) {
  .face-review {
    padding-inline: 8px;
    scroll-margin-top: 54px;
  }
  .face-review.has-selection {
    padding-bottom: 194px;
  }
  .review-grid {
    grid-template-columns: repeat(auto-fill, minmax(96px, 1fr));
    gap: 7px;
  }
  .review-actions {
    padding: 6px 8px 8px;
    gap: 4px;
  }
  .review-buttons {
    gap: 4px;
  }
  .review-buttons .v-btn {
    padding-inline: 8px;
    font-size: 0.75rem;
    letter-spacing: normal;
  }
}
</style>
