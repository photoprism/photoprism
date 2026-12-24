<template>
  <div class="p-page p-page-face-review">
    <template v-if="active">
      <div v-if="cluster !== '' || skipped !== '' || selectedOnly !== false" class="review-scope d-flex align-center flex-wrap ga-2 px-4 py-2">
        <strong v-if="skipped">{{ $gettext("Skipped Faces") }}</strong>
        <template v-if="cluster">
          <v-btn class="action-back-groups" variant="tonal" size="small" prepend-icon="mdi-arrow-left" :to="groupsRoute">
            {{ $gettext("Groups") }}
          </v-btn>
          <strong>{{ $gettext("Unidentified") }}</strong>
        </template>
        <template v-if="selectedOnly">
          <v-icon size="18">mdi-image-multiple</v-icon>
          <strong>{{ $gettext("Selected Photos") }} · {{ photos.length }}</strong>
        </template>
        <v-spacer></v-spacer>
        <v-btn variant="text" size="small" @click="showLibrary">{{ $gettext("Show All Faces") }}</v-btn>
      </div>
      <!-- The mobile app bar sits above v-main. Keep the temporary drawer
           and its scrim together above it, including the close button. -->
      <teleport to="body" :disabled="!compact">
        <v-navigation-drawer
          id="face-review-queue"
          location="end"
          tag="aside"
          color="background"
          class="review-queue"
          :aria-label="$gettext('Correction Queue')"
          :model-value="!compact || mobileOpen"
          :mobile="compact"
          :temporary="compact"
          :permanent="!compact"
          :rail="!compact && collapsed"
          :width="compact ? Math.min(336, $vuetify.display.width - 24) : 336"
          :rail-width="52"
          touchless
          disable-resize-watcher
          @update:model-value="mobileOpen = compact && $event"
          @keydown.esc.stop="setExpanded(false)"
        >
          <div v-if="!compact && collapsed" class="queue-rail">
            <v-btn
              class="queue-toggle"
              variant="text"
              icon
              :aria-label="queueTitle"
              :title="queueTitle"
              aria-expanded="false"
              @click="setExpanded(true)"
            >
              <v-badge :model-value="!!badge" :content="badge" :color="badgeColor">
                <v-icon>mdi-format-list-checks</v-icon>
              </v-badge>
            </v-btn>
            <v-progress-circular
              v-if="inProgress.length"
              size="24"
              width="3"
              color="highlight"
              :aria-label="summary"
              :indeterminate="current.State === 'queued'"
              :model-value="(100 * current.Processed) / current.Total"
            ></v-progress-circular>
          </div>
          <template v-else>
            <v-toolbar color="background" density="comfortable" class="queue-header">
              <v-btn
                class="queue-toggle"
                :icon="$isRtl ? 'mdi-chevron-left' : 'mdi-chevron-right'"
                :aria-label="$gettext('Minimize')"
                :title="$gettext('Minimize')"
                aria-expanded="true"
                @click="setExpanded(false)"
              ></v-btn>
              <v-toolbar-title>{{ $gettext("Correction Queue") }}</v-toolbar-title>
            </v-toolbar>
            <v-alert v-if="queueError" type="warning" variant="tonal" density="compact" class="mx-2">
              {{ queueError }}
              <v-btn variant="text" size="small" @click="readQueue">{{ $gettext("Retry") }}</v-btn>
            </v-alert>
            <div class="queue-summary" aria-live="polite">
              <v-icon size="18">mdi-format-list-checks</v-icon>
              <span>{{ summary }}</span>
            </div>
            <div v-for="job in visibleJobs" :key="job.ID" class="queue-row">
              <v-icon :color="needsAttention(job) ? 'warning' : job.State === 'done' ? 'success' : 'highlight'" size="20">
                {{ statusIcon(job) }}
              </v-icon>
              <div class="queue-main">
                <strong>{{ jobLabel(job) }}</strong>
                <div class="queue-caption">{{ jobStatus(job) }}</div>
                <v-progress-linear v-if="isPending(job)" :indeterminate="job.State === 'queued'" :model-value="job.Processed" :max="job.Total || 1" height="4" rounded class="mt-2" color="highlight" />
                <div v-if="job.Error" class="text-warning text-caption">{{ jobError(job) }}</div>
                <v-btn
                  v-if="job.Skipped && !isPending(job)"
                  class="action-review-skipped mt-2 me-2"
                  size="small"
                  variant="tonal"
                  prepend-icon="mdi-face-recognition"
                  :aria-label="$gettext('Review Skipped Faces')"
                  :disabled="skipped === job.ID"
                  @click="reviewSkipped(job)"
                >
                  {{ $gettext("Review") }}
                </v-btn>
                <v-btn v-if="job.CanUndo" size="small" variant="tonal" prepend-icon="mdi-undo" class="action-undo-faces mt-2" :disabled="!!undoing" :loading="undoing === job.ID" @click="undo(job)">
                  {{ $gettext("Undo") }}
                </v-btn>
              </div>
            </div>
            <p v-if="jobs.length" class="text-caption text-medium-emphasis pa-4">
              {{ $gettext("Undo is available for the last 20 batches in this session for up to an hour, until the server restarts.") }}
            </p>
          </template>
        </v-navigation-drawer>
      </teleport>
      <v-alert v-if="cluster === null || skipped === null || selectedOnly === null" class="ma-3" variant="tonal" type="info">{{ $gettext("Selection not found") }}</v-alert>
      <v-alert v-else-if="selectedOnly && !photos.length" class="ma-3" variant="tonal" type="info">{{ $gettext("No photos selected") }}</v-alert>
      <p-photo-face-review-dialog
        v-else
        :key="(selectedOnly ? 'selection' : 'library') + cluster + skipped"
        :visible="active"
        :cluster="cluster"
        :skipped="skipped"
        :photos="photos"
        :pending="pending"
        :refresh-key="refreshKey"
        :exclude="exclude"
        @queued="queued"
        @reset-exclusions="reviewed = []"
      >
        <template #queue>
          <v-btn
            v-if="compact"
            class="queue-open"
            variant="text"
            icon
            :aria-label="queueTitle"
            :title="queueTitle"
            aria-controls="face-review-queue"
            :aria-expanded="mobileOpen"
            @click="setExpanded(true)"
          >
            <v-badge :model-value="!!badge" :content="badge" :color="badgeColor">
              <v-icon>mdi-format-list-checks</v-icon>
            </v-badge>
          </v-btn>
        </template>
      </p-photo-face-review-dialog>
    </template>
  </div>
</template>

<script>
import $api from "common/api";
import { getAppStorage } from "common/storage";
import Photo from "model/photo";
import PPhotoFaceReviewDialog from "component/photo/face-review/dialog.vue";

const collapsedKey = "people.review.queue.collapsed";

export default {
  name: "PPageFaceReview",
  components: { PPhotoFaceReviewDialog },
  props: {
    active: Boolean,
    staticFilter: { type: Object, default: () => ({}) },
  },
  data() {
    return {
      jobs: [],
      reviewed: [],
      queueError: "",
      collapsed: getAppStorage().getItem(collapsedKey) === "true",
      mobileOpen: false,
      refreshKey: 0,
      timer: null,
      request: 0,
      undoing: "",
    };
  },
  computed: {
    compact() {
      return this.$vuetify.display.smAndDown;
    },
    queueTitle() {
      return this.$gettext("Correction Queue") + " · " + (this.queueError || this.summary);
    },
    badgeColor() {
      return this.queueError || this.needsAttention(this.current) ? "warning" : "highlight";
    },
    badge() {
      return this.queueError ? "!" : this.inProgress.length || this.jobs.length;
    },
    // Never turn a malformed or repeated scope into a library-wide review.
    selectedOnly() {
      if (!Object.hasOwn(this.$route.query, "selection")) {
        return false;
      }
      return this.$route.query.selection === "1" ? true : null;
    },
    skipped() {
      const { skipped } = this.$route.query;
      if (skipped === undefined) {
        return "";
      }
      return typeof skipped === "string" && /^b[a-z0-9]{15}$/.test(skipped) ? skipped : null;
    },
    cluster() {
      const { cluster } = this.$route.query;
      if (cluster === undefined) {
        return "";
      }
      return typeof cluster === "string" && /^[A-Z2-7]{32}$/i.test(cluster) ? cluster.toUpperCase() : null;
    },
    // Preserve the New tab's visibility setting when returning to its group list.
    groupsRoute() {
      return { name: "people_faces", query: this.$route.query.hidden === "yes" ? { hidden: "yes" } : {} };
    },
    photos() {
      return this.selectedOnly ? [...new Set(this.$clipboard.selection)] : [];
    },
    inProgress() {
      return this.jobs.filter(this.isPending);
    },
    pending() {
      return this.inProgress.flatMap((job) => job.MarkerUIDs || []);
    },
    exclude() {
      // Explicit refresh resets history, but a batch still running must stay
      // excluded even if it finishes between the poll and the preview request.
      return this.jobs
        .filter((job) => job.Action !== "undo" && (this.isPending(job) || this.reviewed.includes(job.ID)))
        .slice(0, 20)
        .map((job) => job.ID)
        .join(",");
    },
    current() {
      return this.inProgress.find((job) => job.State === "running") || this.inProgress.at(-1) || this.jobs[0];
    },
    visibleJobs() {
      // The server returns newest first. Keep pending work in execution order.
      return [...this.inProgress.toReversed(), ...this.jobs.filter((job) => !this.isPending(job))];
    },
    summary() {
      if (this.inProgress.length) {
        return this.$gettext("%{n} in progress", { n: this.inProgress.length });
      }
      return this.jobs.length ? this.$gettext("Recent Batches") + " · " + this.jobs.length : this.$gettext("Empty");
    },
  },
  watch: {
    active: {
      immediate: true,
      handler(active) {
        this.stopPolling();
        if (active) {
          this.readQueue();
        } else {
          this.mobileOpen = false;
          this.reviewed = [];
        }
      },
    },
  },
  beforeUnmount() {
    this.stopPolling();
  },
  methods: {
    setExpanded(value) {
      if (this.compact) {
        this.mobileOpen = value;
      } else {
        this.collapsed = !value;
        getAppStorage().setItem(collapsedKey, String(this.collapsed));
      }
    },
    showLibrary() {
      this.$router.replace({ name: "people_review" });
    },
    reviewSkipped(job) {
      // Reload through the normal preview API so access, names and revisions
      // are current, even if the face has moved out of the original group.
      this.mobileOpen = false;
      this.reviewed = [];
      this.$router.push({ name: "people_review", query: { skipped: job.ID } });
    },
    isPending(job) {
      return job.State === "queued" || job.State === "running";
    },
    needsAttention(job) {
      return job?.State === "failed" || job?.Failed || job?.Skipped;
    },
    statusIcon(job) {
      if (this.needsAttention(job)) {
        return "mdi-alert-circle-outline";
      }
      return { queued: "mdi-clock-outline", running: "mdi-progress-clock", done: "mdi-check-circle-outline" }[job.State];
    },
    jobLabel(job) {
      if (job.Action === "assign" && job.Name) {
        return this.$gettext("Assign to %{name}", { name: job.Name });
      }
      return {
        assign: this.$gettext("Assign Person"),
        reject: this.$gettext("Remove Identification"),
        invalid: this.$gettext("Not a Face"),
        undo: this.$gettext("Undo"),
      }[job.Action];
    },
    jobError(job) {
      const reasons = {
        access: this.$gettext("This session can no longer edit faces."),
        stale: this.$gettext("The person changed. Refresh the list and try again."),
        busy: this.$gettext("Face processing is busy. Try again later."),
        finalize: this.$gettext("Some photo details could not be refreshed."),
      };
      return reasons[job.Error] || this.$gettext("Some faces could not be updated.");
    },
    jobStatus(job) {
      const status = { queued: this.$gettext("Queued"), running: this.$gettext("Processing"), done: this.$gettext("Completed"), failed: this.$gettext("Failed") };
      const details = [status[job.State], job.Processed + " / " + job.Total];
      if (!this.isPending(job)) {
        details.push(this.$gettext("%{n} changed", { n: job.Changed }));
      }
      if (job.Skipped) {
        details.push(this.$gettext("%{n} skipped", { n: job.Skipped }));
      }
      if (job.Failed) {
        details.push(this.$gettext("%{n} failed", { n: job.Failed }));
      }
      return details.join(" · ");
    },
    stopPolling() {
      clearTimeout(this.timer);
      this.request++;
    },
    queued(job) {
      this.stopPolling();
      this.jobs = [job, ...this.jobs.filter((item) => item.ID !== job.ID)];
      // The grid hides submitted tiles locally. A completely stale selection
      // can finish at submission without ever passing through the worker.
      if (!this.isPending(job)) {
        this.refreshFaces();
      }
      if (this.active && this.inProgress.length) {
        this.timer = setTimeout(this.readQueue, 250);
      }
    },
    refreshFaces() {
      Photo.clearCache();
      this.refreshKey++;
    },
    async readQueue() {
      this.stopPolling();
      const request = this.request;
      try {
        const { data } = await $api.get("face-review/jobs");
        if (request !== this.request) {
          return;
        }
        const previous = this.inProgress.map((job) => job.ID);
        const finished = previous.some((id) => !data.some((job) => job.ID === id && this.isPending(job)));
        // Keep successful corrections out of this pass. The server filters only
        // changed markers and restores them if their batch is undone.
        this.reviewed = data
          .filter((job) => job.Action !== "undo" && job.Changed && (previous.includes(job.ID) || this.reviewed.includes(job.ID)))
          .map((job) => job.ID);
        this.jobs = data;
        this.queueError = "";
        if (finished) {
          this.refreshFaces();
        }
      } catch {
        if (request === this.request) {
          this.queueError = this.$gettext("Could not load the correction queue.");
        }
      }
      if (request === this.request && this.active && this.inProgress.length) {
        this.timer = setTimeout(this.readQueue, this.queueError ? 5000 : 1000);
      }
    },
    async undo(job) {
      if (this.undoing || !job.CanUndo) {
        return;
      }
      this.undoing = job.ID;
      try {
        const { data } = await $api.post("face-review/jobs/" + encodeURIComponent(job.ID) + "/undo");
        job.CanUndo = false;
        this.queued(data);
      } catch {
        this.queueError = this.$gettext("Could not undo this batch. Refresh the queue and try again.");
      } finally {
        this.undoing = "";
      }
    },
  },
};
</script>

<style scoped>
.queue-header {
  position: sticky;
  top: 0;
  z-index: 1;
}
.queue-rail {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding-top: 8px;
}
.queue-summary,
.queue-row {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 16px;
  border-bottom: thin solid rgba(var(--v-border-color), var(--v-border-opacity));
}
.queue-summary {
  align-items: center;
  padding-block: 8px;
  background: rgba(var(--v-theme-on-background), 0.045);
  font-size: 0.875rem;
}
.queue-main {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 0.875rem;
}
.queue-caption {
  margin-top: 4px;
  opacity: 0.8;
  font-size: 0.8125rem;
}
</style>
