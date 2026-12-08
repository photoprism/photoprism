<template>
  <section ref="header" class="p-album-header" :class="{ 'album-header--placeholder': !imageUrl }" :style="[tone, { '--album-header-min-height': `${minimumHeight}px` }]" :aria-label="album.Title">
    <img v-if="imageUrl" ref="image" :key="imageUrl" class="album-header-image" :src="imageUrl" alt="" decoding="async" @load="onImageLoad" @error="onImageError" />
    <div ref="copy" class="album-header-copy">
      <h1><bdi>{{ $util.balanceBidi(album.Title) }}</bdi></h1>
      <div v-if="album.Description" class="album-header-description" :style="descriptionHeight === null ? {} : { height: `${descriptionHeight}px` }">
        <p ref="description">{{ album.Description }}</p>
      </div>
      <button v-if="overflowing || expanded" type="button" class="album-header-more" :aria-expanded="expanded" @click="toggleDescription">
        {{ expanded ? $gettext("Show Less") : $gettext("Show More") }}
        <v-icon size="16">{{ expanded ? 'mdi-chevron-up' : 'mdi-chevron-down' }}</v-icon>
      </button>
    </div>
  </section>
</template>

<script>
import { albumCoverBlurred, albumCoverFrame, albumCoverTone, albumCollapseProgress } from "common/album-view";

const albumCoverSize = "cover";

export default {
  name: "PAlbumHeader",
  props: {
    album: { type: Object, required: true },
    revision: { type: Number, default: 0 },
  },
  emits: ["appearance", "collapsed", "collapse-progress"],
  // data initializes cover error and layout state.
  data() {
    return { failedCover: "", tone: albumCoverTone([]), expanded: false, overflowing: false, minimumHeight: 0, toneLayout: "", descriptionHeight: null };
  },
  computed: {
    // coverUrl uses the normal album thumbnail and refreshes automatic covers after album events.
    coverUrl() {
      if (!this.album.UID) {
        return "";
      }
      const url = this.album.thumbnailUrl(albumCoverSize);
      return !this.album.Thumb && this.revision ? `${url}?v=${this.revision}` : url;
    },
    // imageUrl hides the cover after the current image fails to load.
    imageUrl() {
      return this.coverUrl === this.failedCover ? "" : this.coverUrl;
    },
  },
  watch: {
    // coverUrl clears the previous sample when a new cover starts loading.
    coverUrl() {
      this.failedCover = "";
      this.resetTone();
    },
    // album.Description recalculates truncation after metadata edits.
    "album.Description"() {
      this.expanded = false;
      this.$nextTick(this.measure);
    },
  },
  // mounted observes header visibility and responsive layout changes.
  mounted() {
    this.resizeObserver = new ResizeObserver(this.queueMeasure);
    this.resizeObserver.observe(this.$refs.header);
    this.resizeObserver.observe(this.$refs.copy);
    window.addEventListener("scroll", this.queueScroll, { passive: true, capture: true });
    this.updateCollapse();
  },
  // beforeUnmount disconnects observers and cancels scheduled measurements.
  beforeUnmount() {
    this.resizeObserver?.disconnect();
    window.removeEventListener("scroll", this.queueScroll, { capture: true });
    cancelAnimationFrame(this.scrollFrame);
    cancelAnimationFrame(this.layoutFrame);
  },
  methods: {
    // queueMeasure batches layout changes while the description expands.
    queueMeasure() {
      if (!this.layoutFrame) {
        this.layoutFrame = requestAnimationFrame(() => {
          this.layoutFrame = 0;
          this.measure();
        });
      }
    },
    // queueScroll batches scroll geometry reads into a single animation frame.
    queueScroll() {
      if (!this.scrollFrame) {
        this.scrollFrame = requestAnimationFrame(() => {
          this.scrollFrame = 0;
          this.updateCollapse();
        });
      }
    },
    // updateCollapse reports a continuous transition into the normal toolbar.
    updateCollapse() {
      const header = this.$refs.header;
      if (!header) {
        return;
      }
      const toolbar = header.parentElement?.querySelector(".p-album-toolbar .v-toolbar");
      const progress = albumCollapseProgress(header.getBoundingClientRect().bottom, toolbar?.getBoundingClientRect().bottom || 48);
      this.$emit("collapse-progress", progress);
      this.$emit("collapsed", progress >= 1);
    },
    // measure fits the cover and checks whether the description needs expansion.
    measure() {
      const header = this.$refs.header;
      const image = this.$refs.image;
      if (!header) {
        return;
      }
      this.updateCollapse();
      const toolbarHeight = header.parentElement?.querySelector(".p-album-toolbar .v-toolbar")?.clientHeight || 48;
      const captionHeight = this.$refs.copy?.clientHeight || 0;
      this.minimumHeight = toolbarHeight + captionHeight + 120;
      const description = this.$refs.description;
      if (description) {
        const lineHeight = parseFloat(getComputedStyle(description).lineHeight) || 24;
        const shortenedHeight = Math.min(description.scrollHeight, lineHeight * 2);
        this.overflowing = description.scrollHeight > shortenedHeight + 1;
        this.descriptionHeight = this.expanded ? description.scrollHeight : shortenedHeight;
      }
      if (image?.complete && image.naturalWidth && image.getAttribute("src") === this.imageUrl) {
        this.updateTone();
      }
    },
    // onImageLoad measures a decoded image before updating its shading.
    onImageLoad() {
      this.measure();
    },
    // updateTone samples the displayed cover behind the caption and toolbar.
    updateTone() {
      const header = this.$refs.header;
      const image = this.$refs.image;
      const copy = this.$refs.copy;
      const { width, height, left, top } = albumCoverFrame(header.clientWidth, header.clientHeight, image.naturalWidth, image.naturalHeight);
      const copyLeft = copy.offsetLeft;
      const copyTop = copy.offsetTop;
      const copyWidth = copy.offsetWidth;
      const copyHeight = copy.offsetHeight;
      const toolbarHeight = header.parentElement?.querySelector(".p-album-toolbar .v-toolbar")?.clientHeight || 48;
      const layout = [this.imageUrl, width, height, left, top, header.clientWidth, header.clientHeight, copyLeft, copyTop, copyWidth, copyHeight, toolbarHeight].join(":");
      if (layout === this.toneLayout || !width || !height || !copyWidth || !copyHeight) {
        return;
      }
      try {
        const canvas = document.createElement("canvas");
        const context = canvas.getContext("2d", { willReadFrequently: true });

        // Cross-origin covers without CORS remain visible and use the default shade.
        canvas.width = header.clientWidth;
        canvas.height = header.clientHeight;
        context.drawImage(image, left, top, width, height);
        const caption = context.getImageData(copyLeft, copyTop, copyWidth, copyHeight).data;
        const toolbar = context.getImageData(0, 0, canvas.width, toolbarHeight).data;
        this.tone = albumCoverTone(albumCoverBlurred(caption, copyWidth, copyHeight), albumCoverBlurred(toolbar, canvas.width, toolbarHeight));
      } catch {
        this.tone = albumCoverTone([]);
      }
      this.toneLayout = layout;
      this.$emit("appearance", this.tone);
    },
    // onImageError supplies a readable themed placeholder when no cover can be loaded.
    onImageError(event) {
      if (event.target === this.$refs.image) {
        this.failedCover = this.coverUrl;
        this.resetTone();
      }
    },
    // resetTone applies the default shade until the current cover can be sampled.
    resetTone() {
      this.toneLayout = "";
      this.tone = albumCoverTone([]);
      this.$emit("appearance", this.tone);
    },
    // toggleDescription expands or shortens the caption and measures the resulting frame.
    toggleDescription() {
      this.expanded = !this.expanded;
      this.$nextTick(this.measure);
    },
  },
};
</script>
