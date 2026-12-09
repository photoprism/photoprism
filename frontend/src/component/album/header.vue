<template>
  <section ref="header" class="p-album-header" :class="{ 'album-header--placeholder': !imageUrl }" :style="[tone, { '--album-header-min-height': `${minimumHeight}px` }]" :aria-label="album.Title">
    <img v-if="imageUrl" ref="image" :key="imageUrl" class="album-header-image" :src="imageUrl" alt="" decoding="async" @load="onImageLoad" @error="onImageError" />
    <div ref="copy" class="album-header-copy" :style="descriptionStyle">
      <h1 class="text-selectable"><bdi>{{ $util.balanceBidi(album.Title) }}</bdi></h1>
      <div
        v-if="album.Description"
        class="album-header-description"
        :class="{ 'album-header-description--faded': overflowing && !expanded, 'album-header-description--animated': animating }"
        :style="descriptionHeight === null ? {} : { height: `${descriptionHeight}px`, maxHeight: 'none' }"
        @transitionrun="onDescriptionResizing"
        @transitionend="onDescriptionResized"
        @transitioncancel="onDescriptionResized"
      >
        <p ref="description" class="text-selectable">{{ album.Description }}</p>
      </div>
      <button v-if="overflowing || expanded" ref="more" type="button" class="album-header-more" :aria-expanded="expanded" @click="toggleDescription">
        {{ expanded ? $gettext("Show Less") : $gettext("Show More") }}
        <v-icon size="16">{{ expanded ? 'mdi-chevron-up' : 'mdi-chevron-down' }}</v-icon>
      </button>
    </div>
  </section>
</template>

<script>
import { albumCoverBlur, albumCoverBlurred, albumCoverFrame, albumCoverTone, albumCollapseProgress, albumScrimWeight } from "common/album-view";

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
    return { failedCover: "", tone: albumCoverTone([]), expanded: false, overflowing: false, minimumHeight: 0, toneLayout: "", descriptionHeight: null, descriptionLine: 0, moreWidth: 0, resizing: false, animating: false };
  },
  computed: {
    // coverBand is the height of the cover shown between the toolbar and the caption, smaller on phones.
    coverBand() {
      return this.$vuetify?.display?.xs ? 56 : 120;
    },
    // descriptionStyle passes the measured line height and Show More width to the description fade.
    descriptionStyle() {
      const style = {};
      if (this.descriptionLine) {
        style["--album-description-line"] = `${this.descriptionLine}px`;
      }
      if (this.moreWidth) {
        style["--album-description-more"] = `${this.moreWidth}px`;
      }
      return style;
    },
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
      this.resizing = false;
      this.animating = false;
      this.$nextTick(this.measure);
    },
    // album.Title resamples the shade, as a new title can cover other parts of the full-width caption.
    "album.Title"() {
      this.$nextTick(this.measure);
    },
  },
  // mounted observes header visibility and responsive layout changes.
  mounted() {
    this.resizeObserver = new ResizeObserver(this.queueMeasure);
    this.resizeObserver.observe(this.$refs.header);
    this.resizeObserver.observe(this.$refs.copy);
    this.observeToolbar();
    window.addEventListener("scroll", this.queueScroll, { passive: true, capture: true });
    this.updateCollapse();
  },
  // beforeUnmount disconnects observers and cancels scheduled measurements.
  beforeUnmount() {
    this.resizeObserver?.disconnect();
    this.toolbarObserver?.disconnect();
    window.removeEventListener("scroll", this.queueScroll, { capture: true });
    cancelAnimationFrame(this.scrollFrame);
    cancelAnimationFrame(this.layoutFrame);
  },
  methods: {
    // observeToolbar remeasures when opening search or switching between compact and cover mode changes the toolbar.
    observeToolbar() {
      const toolbar = this.$refs.header?.parentElement?.querySelector(".p-album-toolbar");
      this.toolbarObserver?.disconnect();
      if (toolbar) {
        this.toolbarObserver = new MutationObserver(this.queueMeasure);
        this.toolbarObserver.observe(toolbar, { childList: true, subtree: true, attributes: true, attributeFilter: ["class"] });
      }
    },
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
      this.minimumHeight = toolbarHeight + captionHeight + this.coverBand;
      const description = this.$refs.description;
      if (description) {
        const lineHeight = parseFloat(getComputedStyle(description).lineHeight) || 24;
        // Up to four lines are shown in full; longer text shows three and fades out the fourth behind Show More.
        const shortenedHeight = Math.min(description.scrollHeight, lineHeight * 4);
        this.overflowing = description.scrollHeight > shortenedHeight + 1;
        this.descriptionLine = lineHeight;
        this.$nextTick(() => {
          this.moreWidth = this.$refs.more?.offsetWidth || 0;
        });
        this.descriptionHeight = this.expanded ? description.scrollHeight : shortenedHeight;
      } else {
        this.overflowing = false;
        this.descriptionHeight = null;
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
      // The compact toolbar does not show the shade, and its narrower back link would only force a resample.
      const bar = header.parentElement?.querySelector(".p-album-toolbar .v-toolbar");
      if (bar && !bar.classList.contains("album-toolbar--cover")) {
        return;
      }
      const { width, height, left, top } = albumCoverFrame(header.clientWidth, header.clientHeight, image.naturalWidth, image.naturalHeight);
      const { left: copyLeft, width: copyWidth } = this.captionFrame();
      const copyTop = copy.offsetTop;
      const copyHeight = copy.offsetHeight;
      const toolbarHeight = header.parentElement?.querySelector(".p-album-toolbar .v-toolbar")?.clientHeight || 48;
      const toolbarFrames = this.toolbarFrames();
      // Text other than the title, such as the description or Show More, needs the contrast for regular text.
      const captionRatio = this.album.Description || this.overflowing || this.expanded ? 4.5 : 3;
      const [captionWeight, toolbarWeight] = this.scrimWeights(bar);
      const layout = [this.imageUrl, width, height, left, top, header.clientWidth, header.clientHeight, copyLeft, copyTop, copyWidth, copyHeight, toolbarHeight, JSON.stringify(toolbarFrames), captionRatio, captionWeight, toolbarWeight].join(":");
      if (this.resizing || layout === this.toneLayout || !width || !height || !copyWidth || !copyHeight) {
        return;
      }
      try {
        const canvas = document.createElement("canvas");
        const context = canvas.getContext("2d", { willReadFrequently: true });

        // Cross-origin covers without CORS remain visible and use the default shade.
        canvas.width = header.clientWidth;
        canvas.height = header.clientHeight;
        // A translucent cover, such as the placeholder, is sampled over the background it is shown on.
        context.fillStyle = getComputedStyle(header).backgroundColor;
        context.fillRect(0, 0, canvas.width, canvas.height);
        context.drawImage(image, left, top, width, height);
        const caption = this.blurredRegion(canvas, context, copyLeft, copyTop, copyWidth, copyHeight, captionWeight);
        const toolbar = toolbarFrames.reduce((samples, frame) => samples.concat(Array.from(this.blurredRegion(canvas, context, frame.left, 0, frame.width, toolbarHeight, toolbarWeight))), []);
        this.tone = albumCoverTone(caption, toolbar, captionRatio);
      } catch {
        this.tone = albumCoverTone([]);
      }
      this.toneLayout = layout;
      this.$emit("appearance", this.tone);
    },
    // blurredRegion samples a canvas region with a margin of three blur deviations and returns what the blur shows there.
    blurredRegion(canvas, context, left, top, width, height, weight = 1) {
      const margin = albumCoverBlur * 3;
      const x = Math.max(0, Math.floor(left - margin));
      const y = Math.max(0, Math.floor(top - margin));
      const w = Math.min(canvas.width, Math.ceil(left + width + margin)) - x;
      const h = Math.min(canvas.height, Math.ceil(top + height + margin)) - y;
      const pixels = context.getImageData(x, y, w, h).data;
      return albumCoverBlurred(pixels, w, h, { left: left - x, top: top - y, width, height }, albumCoverBlur, weight);
    },
    // scrimWeights returns how much of the blur shows behind the least blurred text of the caption and of the toolbar,
    // from the fade and ramp lengths of their scrims: the top of the title and the bottom of the toolbar content.
    scrimWeights(bar) {
      const copy = this.$refs.copy;
      const caption = getComputedStyle(copy, "::before");
      const length = (style) => parseFloat(style.getPropertyValue("--album-scrim-length"));
      const fade = (style) => parseFloat(style.getPropertyValue("--album-scrim-fade"));
      const captionWeight = albumScrimWeight(length(caption) + (parseFloat(getComputedStyle(copy).paddingTop) || 0), fade(caption));
      if (!bar) {
        return [captionWeight, 1];
      }
      const toolbar = getComputedStyle(bar, "::before");
      return [captionWeight, albumScrimWeight(length(toolbar), fade(toolbar))];
    },
    // toolbarFrames returns the parts of the toolbar band that hold its back link and actions, which its tone is sampled from.
    toolbarFrames() {
      const header = this.$refs.header;
      const origin = header.getBoundingClientRect().left;
      const frames = [".album-back-link", ".album-toolbar-actions"]
        .map((selector) => header.parentElement?.querySelector(`.p-album-toolbar ${selector}`)?.getBoundingClientRect())
        .filter((rect) => rect?.width > 0)
        .map((rect) => ({ left: Math.max(0, rect.left - origin - 8), width: rect.width + 16 }));
      return frames.length ? frames : [{ left: 0, width: header.clientWidth }];
    },
    // captionFrame returns the part of the full-width caption that its text occupies, which the tone is sampled from.
    captionFrame() {
      const copy = this.$refs.copy;
      const style = getComputedStyle(copy);
      const origin = copy.getBoundingClientRect().left;
      let start = copy.offsetWidth;
      let end = 0;
      for (const child of copy.children) {
        const range = document.createRange();
        range.selectNodeContents(child);
        const text = range.getBoundingClientRect?.();
        // Measures the rendered text, or the element where a layout gives no text geometry.
        const [left, width] = text?.width ? [text.left - origin, text.width] : [child.offsetLeft, child.offsetWidth];
        start = Math.min(start, left);
        end = Math.max(end, left + width);
      }
      if (end <= start) {
        return { left: copy.offsetLeft, width: copy.offsetWidth };
      }
      const left = Math.max(0, start - (parseFloat(style.paddingLeft) || 0));
      const right = Math.min(copy.offsetWidth, end + (parseFloat(style.paddingRight) || 0));
      return { left: copy.offsetLeft + left, width: right - left };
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
    // onDescriptionResized samples the shade once the description has finished changing its height.
    // onDescriptionResizing marks the caption as resizing while its height changes.
    onDescriptionResizing(event) {
      if (event?.propertyName === "height") {
        this.resizing = true;
      }
    },
    onDescriptionResized(event) {
      if (event?.propertyName && event.propertyName !== "height") {
        return;
      }
      this.resizing = false;
      this.animating = false;
      this.measure();
    },
    // toggleDescription expands or shortens the caption and measures the resulting frame.
    toggleDescription() {
      this.animating = true;
      this.expanded = !this.expanded;
      this.$nextTick(this.measure);
    },
  },
};
</script>
