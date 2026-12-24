<template>
  <div>
    <div v-if="selection.length > 0" class="clipboard-container">
      <v-speed-dial
        id="t-clipboard"
        v-model="expanded"
        :class="`p-clipboard p-photo-clipboard`"
        :end="!rtl"
        :start="rtl"
        :attach="true"
        location="top"
        transition="slide-y-reverse-transition"
        offset="12"
      >
        <template #activator="{ props }">
          <v-btn v-bind="props" icon size="52" color="highlight" variant="elevated" density="comfortable" class="action-menu opacity-95 ma-5">
            <span class="count-clipboard">{{ selection.length }}</span>
          </v-btn>
        </template>

        <v-btn
          v-if="canShare && canServiceUpload && context !== contexts.Archive && context !== contexts.Hidden && context !== contexts.Review"
          key="action-share"
          :title="$gettext('Share')"
          icon="mdi-share"
          color="share"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-share"
          @click.stop="dialog.share = true"
        ></v-btn>
        <v-btn
          v-if="canApprove && context === contexts.Review"
          key="action-approve"
          :title="$gettext('Approve')"
          icon="mdi-check-bold"
          color="share"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-approve"
          @click.stop="batchApprove"
        ></v-btn>
        <v-btn
          v-if="canArchive && !album && context === contexts.Archive && context !== contexts.Hidden"
          key="action-restore"
          :title="$gettext('Restore')"
          icon="mdi-archive-arrow-up"
          color="share"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-restore"
          @click.stop="batchRestore"
        ></v-btn>
        <v-btn
          v-if="canReviewFaces && context !== contexts.Archive && context !== contexts.Hidden"
          key="action-review-faces"
          :title="$gettext('Review Faces')"
          :aria-label="$gettext('Review Faces')"
          icon="mdi-face-recognition"
          color="edit"
          variant="elevated"
          density="comfortable"
          :disabled="!selection.length || busy"
          class="action-review-faces"
          @click.stop="reviewFaces"
        ></v-btn>
        <v-btn
          v-if="canEdit"
          key="action-edit"
          :title="$gettext('Edit')"
          icon="mdi-pencil"
          color="edit"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-edit"
          @click.stop="edit"
        ></v-btn>
        <v-btn
          v-if="canTogglePrivate && context !== contexts.Archive && context !== contexts.Hidden"
          key="action-private"
          :title="$gettext('Change private flag')"
          icon="mdi-lock"
          color="private"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-private"
          @click.stop="batchPrivate"
        ></v-btn>
        <v-btn
          v-if="canDownload && context !== contexts.Archive"
          key="action-download"
          :title="$gettext('Download')"
          icon="mdi-download"
          color="download"
          variant="elevated"
          density="comfortable"
          :disabled="busy"
          class="action-download"
          @click.stop="download()"
        ></v-btn>
        <v-btn
          v-if="canEditAlbum && context !== contexts.Archive && context !== contexts.Hidden"
          key="action-album"
          :title="$gettext('Add to album')"
          icon="mdi-bookmark"
          color="album"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-album"
          @click.stop="dialog.album = true"
        ></v-btn>
        <v-btn
          v-if="canArchive && context !== contexts.Archive && context !== contexts.Hidden"
          key="action-archive"
          :title="$pgettext('Verb', 'Archive')"
          icon="mdi-archive"
          color="remove"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-archive"
          @click.stop="archivePhotos"
        ></v-btn>
        <v-btn
          v-if="canEditAlbum && isAlbum"
          key="action-remove"
          :title="$gettext('Remove from Album')"
          icon="mdi-eject"
          color="remove"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-remove"
          @click.stop="removeFromAlbum"
        ></v-btn>
        <v-btn
          v-if="!album && ((canDelete && context === contexts.Archive) || (canDeleteHidden && context === contexts.Hidden))"
          key="action-delete"
          :title="$gettext('Delete')"
          icon="mdi-delete"
          color="remove"
          variant="elevated"
          density="comfortable"
          :disabled="selection.length === 0 || busy"
          class="action-delete"
          @click.stop="deletePhotos"
        ></v-btn>
        <v-btn
          key="action-close"
          icon="mdi-close"
          color="grey-darken-2"
          variant="elevated"
          density="comfortable"
          class="action-clear"
          @click.stop="clearClipboard()"
        ></v-btn>
      </v-speed-dial>
    </div>
    <p-photo-archive-dialog :visible="dialog.archive" @close="dialog.archive = false" @confirm="batchArchive"></p-photo-archive-dialog>
    <p-confirm-dialog
      :visible="dialog.delete"
      :text="$gettext(`Are you sure you want to permanently delete these pictures?`)"
      :action="$gettext('Yes')"
      icon="mdi-delete-outline"
      @close="dialog.delete = false"
      @confirm="batchDelete"
    ></p-confirm-dialog>
    <p-photo-album-dialog :visible="dialog.album" @close="dialog.album = false" @confirm="addToAlbum"></p-photo-album-dialog>
    <p-service-upload
      :visible="dialog.share"
      :items="{ photos: selection }"
      :model="album"
      @close="dialog.share = false"
      @confirm="onShared"
    ></p-service-upload>
  </div>
</template>
<script>
import Axios from "axios";
import $api, { requestErrorDetails } from "common/api";
import $notify from "common/notify";
import download from "common/download";
import Photo from "model/photo";
import * as contexts from "options/contexts";

import PConfirmDialog from "component/confirm/dialog.vue";
import PPhotoAlbumDialog from "component/photo/album/dialog.vue";

export default {
  name: "PPhotoClipboard",
  components: {
    PConfirmDialog,
    PPhotoAlbumDialog,
  },
  props: {
    context: {
      type: String,
      default: contexts.Photos,
    },
    refresh: {
      type: Function,
      default: () => {},
    },
    album: {
      type: Object,
      default: () => {},
    },
  },
  data() {
    const features = this.$config.getSettings().features;
    const canEdit = this.$config.allow("photos", "update") && features.edit;
    const canDelete = this.$config.allow("photos", "delete") && features.delete;
    const canManagePhotos = this.$config.allow("photos", "manage");

    return {
      contexts,
      selection: this.$clipboard.selection,
      canTogglePrivate: canManagePhotos && features.private,
      canArchive: this.$config.allow("photos", "delete") && features.archive,
      canDelete: canDelete,
      canDeleteHidden: canDelete && !features.archive,
      canDownload: this.$config.allow("photos", "download") && features.download,
      canShare: this.$config.allow("photos", "share") && features.share,
      canServiceUpload: this.$config.feature("services") && this.$config.allow("services", "upload"),
      canApprove: canManagePhotos,
      canManage: canManagePhotos && features.albums,
      canEdit: canEdit,
      canReviewFaces: features.people && this.$config.allow("people", "manage") && this.$config.allow("files", "update"),
      canBatchEdit: canEdit && this.$config.allow("photos", "access_all") && features.batchEdit,
      canEditAlbum: this.$config.allow("albums", "update") && features.albums,
      busy: false,
      config: this.$config.values,
      expanded: false,
      isAlbum: this.album && this.album.Type === "album",
      dialog: {
        archive: false,
        delete: false,
        album: false,
        share: false,
      },
      rtl: this.$isRtl,
    };
  },
  methods: {
    reviewFaces() {
      if (this.busy || !this.canReviewFaces || !this.selection.length) {
        return;
      }
      this.expanded = false;
      this.$router.push({ name: "people_review", query: { selection: "1" } });
    },
    clearClipboard() {
      this.$clipboard.clear();
      this.expanded = false;
    },
    batchApprove() {
      if (this.busy || !this.canApprove) {
        return;
      }

      this.busy = true;

      $api
        .post("batch/photos/approve", { photos: this.selection })
        .then(() => this.onApproved())
        .finally(() => {
          this.busy = false;
        });
    },
    onApproved() {
      $notify.success(this.$gettext("Selection approved"));
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    archivePhotos() {
      if (!this.canArchive) {
        return;
      }

      if (!this.canDelete) {
        this.dialog.archive = true;
      } else {
        this.batchArchive();
      }
    },
    batchArchive() {
      if (this.busy || !this.canArchive) {
        return;
      }

      this.busy = true;
      this.dialog.archive = false;

      $api
        .post("batch/photos/archive", { photos: this.selection })
        .then(() => this.onArchived())
        .finally(() => {
          this.busy = false;
        });
    },
    onArchived() {
      $notify.success(this.$gettext("Selection archived"));
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    deletePhotos() {
      if (!this.canDelete) {
        return;
      }

      this.dialog.delete = true;
    },
    batchDelete() {
      if (!this.canDelete) {
        return;
      }

      this.dialog.delete = false;

      // Limit the deletion to pictures in this view's state, as the selection may include others.
      const state = this.context === contexts.Hidden ? "hidden" : "archived";

      $api.post("batch/photos/delete", { photos: this.selection, state }).then(() => this.onDeleted());
    },
    onDeleted() {
      $notify.success(this.$gettext("Permanently deleted"));
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    batchPrivate() {
      $api.post("batch/photos/private", { photos: this.selection }).then(() => this.onPrivateSaved());
    },
    onPrivateSaved() {
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    batchRestore() {
      $api.post("batch/photos/restore", { photos: this.selection }).then(() => this.onRestored());
    },
    onRestored() {
      $notify.success(this.$gettext("Selection restored"));
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    addToAlbum(ppidOrList) {
      if (!ppidOrList || !this.canManage) {
        return;
      }

      // Validate array input
      if (Array.isArray(ppidOrList) && ppidOrList.length === 0) {
        return;
      }

      if (this.busy) {
        return;
      }

      this.busy = true;
      this.dialog.album = false;

      const albumUids = Array.isArray(ppidOrList) ? ppidOrList : [ppidOrList];
      // Deduplicate album UIDs
      const uniqueAlbumUids = [...new Set(albumUids.filter((uid) => uid))];
      const body = { photos: this.selection };

      Promise.all(uniqueAlbumUids.map((uid) => $api.post(`albums/${uid}/photos`, body)))
        .then(() => this.onAdded())
        .catch(() => {
          $notify.error(this.$gettext("Some albums could not be updated"));
        })
        .finally(() => {
          this.busy = false;
        });
    },
    onAdded() {
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    removeFromAlbum() {
      if (!this.album) {
        this.$notify.error(this.$gettext("remove failed: unknown album"));
        return;
      }

      if (this.busy || !this.canManage) {
        return;
      }

      this.busy = true;

      const uid = this.album.UID;

      this.dialog.album = false;

      $api
        .delete(`albums/${uid}/photos`, { data: { photos: this.selection } })
        .then(() => this.onRemoved())
        .finally(() => {
          this.busy = false;
        });
    },
    onRemoved() {
      this.selection.forEach((uid) => Photo.evictCache(uid));
      this.clearClipboard();
    },
    download() {
      if (this.busy || !this.canDownload) {
        return;
      }

      this.busy = true;

      switch (this.selection.length) {
        case 0:
          this.busy = false;
          return;
        case 1:
          new Photo()
            .find(this.selection[0])
            .then((p) => {
              const { downloaded } = p.downloadAll();

              if (downloaded > 0) {
                $notify.success(this.$gettext("Downloading…"));
              } else {
                $notify.warn(this.$gettext("No files available for download"));
              }
            })
            .catch((err) => {
              console.warn("download failed", requestErrorDetails(err));

              // The API client already notifies the user of failed requests.
              if (!Axios.isAxiosError(err)) {
                $notify.warn(this.$gettext("No files available for download"));
              }
            })
            .finally(() => {
              this.busy = false;
            });
          break;
        default:
          $notify.success(this.$gettext("Downloading…"));

          $api
            .post("zip", { photos: this.selection })
            .then((r) => {
              this.onDownload(`${this.$config.apiUri}/zip/${r.data.filename}?t=${this.$config.downloadToken}`);
            })
            .finally(() => {
              this.busy = false;
            });
      }

      this.expanded = false;
    },
    onDownload(path) {
      download(path, "photos.zip");
    },
    edit() {
      if (!this.canEdit) {
        $notify.error(this.$gettext("Disabled"));
        return;
      }

      // Open Edit or Batch Edit Dialog.
      if (!this.canBatchEdit || this.selection.length === 1) {
        this.$event.PubSub.publish("dialog.edit", { selection: this.selection, album: this.album, index: 0 });
      } else {
        this.$event.PubSub.publish("dialog.batchedit", { selection: this.selection, album: this.album, index: 0 });
      }
    },
    onShared() {
      this.dialog.share = false;
      this.clearClipboard();
    },
  },
};
</script>
