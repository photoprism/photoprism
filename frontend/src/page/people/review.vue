<template>
  <div class="p-page p-page-face-review">
    <template v-if="active">
      <div v-if="selectedOnly" class="review-scope d-flex align-center flex-wrap ga-2 px-4 py-2">
        <v-icon size="18">mdi-image-multiple</v-icon>
        <strong>{{ $gettext("Selected Photos") }} · {{ photos.length }}</strong>
        <v-spacer></v-spacer>
        <v-btn variant="text" size="small" @click="showLibrary">{{ $gettext("Show All Faces") }}</v-btn>
      </div>
      <section class="review-queue" :aria-label="$gettext('Correction Queue')">
        <button type="button" class="queue-toggle" :aria-expanded="expanded" @click="expanded = !expanded">
          <v-icon size="20">mdi-format-list-checks</v-icon>
          <strong>{{ $gettext("Correction Queue") }}</strong>
          <span class="queue-summary" aria-live="polite">{{ summary }}</span>
          <v-icon>{{ expanded ? "mdi-chevron-up" : "mdi-chevron-down" }}</v-icon>
        </button>
        <v-alert v-if="queueError" type="warning" variant="tonal" density="compact">
          {{ queueError }}
          <v-btn variant="text" size="small" @click="readQueue">{{ $gettext("Retry") }}</v-btn>
        </v-alert>
        <div v-if="expanded || current" class="queue-rows">
          <div v-for="job in visibleJobs" :key="job.ID" class="queue-row">
            <v-icon :color="job.Failed || job.State === 'failed' ? 'warning' : job.State === 'done' ? 'success' : 'primary'" size="18">
              {{ statusIcon(job) }}
            </v-icon>
            <div class="queue-main">
              <strong>{{ jobLabel(job) }}</strong>
              <span class="queue-caption">{{ jobStatus(job) }}</span>
              <v-progress-linear v-if="isPending(job)" :indeterminate="job.State === 'queued'" :model-value="job.Processed" :max="job.Total || 1" height="3" rounded class="mt-1" />
              <div v-if="job.Error" class="text-warning text-caption">{{ jobError(job) }}</div>
            </div>
            <v-btn v-if="job.CanUndo" size="small" variant="tonal" prepend-icon="mdi-undo" class="action-undo-faces" :disabled="!!undoing" :loading="undoing === job.ID" @click="undo(job)">
              {{ $gettext("Undo") }}
            </v-btn>
          </div>
          <p v-if="expanded" class="text-caption text-medium-emphasis px-4 pb-2">
            {{ $gettext("Undo is available for the last 20 batches in this session for up to an hour, until the server restarts.") }}
          </p>
        </div>
      </section>
      <v-alert v-if="selectedOnly && !photos.length" class="ma-3" variant="tonal" type="info">{{ $gettext("No photos selected") }}</v-alert>
      <p-photo-face-review-dialog
        v-else
        :key="selectedOnly ? 'selection' : 'library'"
        :visible="active"
        :photos="photos"
        :pending="pending"
        :refresh-key="refreshKey"
        @queued="queued"
      />
    </template>
  </div>
</template>

<script>
import $api from "common/api";
import Photo from "model/photo";
import PPhotoFaceReviewDialog from "component/photo/face-review/dialog.vue";

export default {
  name: "PPageFaceReview",
  components: { PPhotoFaceReviewDialog },
  props: {
    active: Boolean,
    staticFilter: { type: Object, default: () => ({}) },
  },
  data() {
    return { jobs: [], queueError: "", expanded: false, refreshKey: 0, timer: null, request: 0, undoing: "" };
  },
  computed: {
    selectedOnly() {
      return this.$route.query.selection === "1";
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
    current() {
      return this.inProgress.find((job) => job.State === "running") || this.inProgress.at(-1) || this.jobs[0];
    },
    visibleJobs() {
      return this.expanded ? this.jobs : this.current ? [this.current] : [];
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
        }
      },
    },
  },
  beforeUnmount() {
    this.stopPolling();
  },
  methods: {
    showLibrary() {
      this.$router.replace({ name: "people_review" });
    },
    isPending(job) {
      return job.State === "queued" || job.State === "running";
    },
    statusIcon(job) {
      if (job.State === "failed" || job.Failed) {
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
    queued(job, uids = []) {
      this.stopPolling();
      const entry = { ...job, MarkerUIDs: job.MarkerUIDs || uids };
      this.jobs = [entry, ...this.jobs.filter((item) => item.ID !== job.ID)];
      if (!this.isPending(job)) {
        this.refreshFaces();
      }
      if (this.active) {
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
        const finished = this.inProgress.some((old) => !data.some((job) => old.ID === job.ID && this.isPending(job)));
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
.review-queue {
  margin: 12px 16px 4px;
  border: 1px solid rgba(var(--v-theme-on-surface), 0.15);
  border-radius: 8px;
}
.queue-toggle, .queue-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 9px 14px;
  width: 100%;
  text-align: start;
}
.queue-toggle:hover {
  background: rgba(var(--v-theme-on-surface), 0.04);
}
.queue-summary {
  margin-inline-start: auto;
  opacity: 0.75;
  font-size: 0.85rem;
}
.queue-rows {
  max-height: 32vh;
  overflow-y: auto;
}
.queue-row {
  border-top: 1px solid rgba(var(--v-theme-on-surface), 0.1);
}
.queue-main {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
}
.queue-caption {
  margin-inline-start: 12px;
  opacity: 0.8;
  font-size: 0.85rem;
}
@media (max-width: 600px) {
  .review-queue { margin: 8px; }
  .queue-toggle, .queue-row { gap: 6px; padding: 8px; font-size: 0.8rem; }
  .queue-caption { display: block; margin: 0; }
}
</style>
