<template>
  <v-text-field
    v-model="coordinateInput"
    :disabled="disabled"
    :hide-details="hideDetails"
    :label="label"
    :placeholder="placeholder"
    :persistent-placeholder="persistentPlaceholder"
    :density="density"
    :validate-on="validateOn"
    :rules="[() => !coordinateInput || isValidCoordinateInput]"
    autocomplete="off"
    autocorrect="off"
    autocapitalize="none"
    class="input-coordinates"
    @keydown.enter.stop="applyCoordinates"
    @update:model-value="onCoordinateInputChange"
    @paste="pastePosition"
  >
    <template v-if="icon" #prepend-inner>
      <v-btn
        v-if="showMapButton"
        :icon="icon"
        density="compact"
        variant="plain"
        :title="mapButtonTitle"
        :disabled="mapButtonDisabled"
        class="action-map"
        @click.stop="$emit('open-map')"
      ></v-btn>
      <v-icon v-else :icon="icon" class="text-disabled"></v-icon>
    </template>
    <template #append-inner>
      <v-btn
        v-if="isDeleted"
        icon="mdi-undo"
        density="compact"
        variant="plain"
        class="action-undo"
        :title="$gettext('Undo')"
        @click.stop="$emit('undo')"
      ></v-btn>
      <v-btn
        v-else-if="isMixed"
        :icon="iconClear"
        density="compact"
        variant="plain"
        class="action-delete"
        :title="$gettext('Clear')"
        @click.stop="$emit('delete')"
      ></v-btn>
      <v-btn
        v-else-if="showUndoButton"
        :icon="iconUndo"
        density="compact"
        variant="plain"
        class="action-undo"
        :title="$gettext('Undo')"
        @click.stop="undoClear"
      ></v-btn>
      <v-btn
        v-else-if="coordinateInput"
        :icon="iconClear"
        density="compact"
        variant="plain"
        class="action-delete"
        :title="$gettext('Clear')"
        @click.stop="clearCoordinates"
      ></v-btn>
    </template>
  </v-text-field>
</template>

<script>
export default {
  name: "PMetaLocationInput",
  props: {
    isMixed: {
      type: Boolean,
      default: false,
    },
    isDeleted: {
      type: Boolean,
      default: false,
    },
    latlng: {
      type: Array,
      default: () => [null, null],
      validator: (value) => Array.isArray(value) && value.length === 2,
    },
    disabled: {
      type: Boolean,
      default: false,
    },
    hideDetails: {
      type: Boolean,
      default: true,
    },
    label: {
      type: String,
      default: "",
    },
    placeholder: {
      type: String,
      default: "37.75267, -122.543",
    },
    persistentPlaceholder: {
      type: Boolean,
      default: false,
    },
    density: {
      type: String,
      default: "comfortable",
    },
    validateOn: {
      type: String,
      default: "input",
    },
    showMapButton: {
      type: Boolean,
      default: false,
    },
    icon: {
      type: String,
      default: "mdi-map-marker",
    },
    mapButtonTitle: {
      type: String,
      default: "",
    },
    mapButtonDisabled: {
      type: Boolean,
      default: false,
    },
    enableUndo: {
      type: Boolean,
      default: true,
    },
    autoApply: {
      type: Boolean,
      default: true,
    },
    debounceDelay: {
      type: Number,
      default: 1000,
    },
  },
  emits: ["update:latlng", "changed", "cleared", "open-map", "delete", "undo"],
  data() {
    return {
      iconClear: "mdi-close-circle",
      iconUndo: "mdi-undo",
      coordinateInput: "",
      inputTimeout: null,
      wasCleared: false,
      lastValidLat: null,
      lastValidLng: null,
    };
  },
  computed: {
    // parsedCoordinateInput returns the typed coordinates as [lat, lng], or null if the input is not a valid position.
    parsedCoordinateInput() {
      if (!this.coordinateInput) {
        return null;
      }

      const parts = this.coordinateInput.split(",").map((part) => part.trim());
      if (parts.length !== 2) {
        return null;
      }

      const lat = parseFloat(parts[0]);
      const lng = parseFloat(parts[1]);

      if (isNaN(lat) || isNaN(lng) || lat < -90 || lat > 90 || lng < -180 || lng > 180) {
        return null;
      }

      return [lat, lng];
    },
    isValidCoordinateInput() {
      return this.parsedCoordinateInput !== null;
    },
    // isPlainCoordinateInput reports whether the input consists of exactly two decimal numbers, so that the
    // field already shows what applying it would set.
    isPlainCoordinateInput() {
      return /^\s*[-+]?(\d+\.?\d*|\.\d+)\s*,\s*[-+]?(\d+\.?\d*|\.\d+)\s*$/.test(this.coordinateInput || "");
    },
    // hasPendingInput reports whether the field holds plain typed coordinates that differ from the current position.
    hasPendingInput() {
      const coordinates = this.parsedCoordinateInput;

      if (!coordinates || !this.isPlainCoordinateInput) {
        return false;
      }

      return coordinates[0] !== Number(this.latlng[0]) || coordinates[1] !== Number(this.latlng[1]);
    },
    showUndoButton() {
      return this.enableUndo && this.wasCleared && this.lastValidLat !== null && this.lastValidLng !== null;
    },
  },
  watch: {
    latlng() {
      this.updateCoordinateInput();
    },
  },
  mounted() {
    this.updateCoordinateInput();
  },
  beforeUnmount() {
    this.cancelInputTimeout();
  },
  methods: {
    updateCoordinateInput() {
      const lat = this.latlng[0];
      const lng = this.latlng[1];

      if (lat !== null && lng !== null && !(lat === 0 && lng === 0) && !isNaN(lat) && !isNaN(lng)) {
        this.coordinateInput = `${parseFloat(lat)}, ${parseFloat(lng)}`;
        this.wasCleared = false;
      } else {
        this.coordinateInput = "";
      }
    },

    onCoordinateInputChange(value) {
      this.coordinateInput = value;
      this.wasCleared = false;

      this.cancelInputTimeout();

      if (this.autoApply) {
        this.inputTimeout = setTimeout(() => {
          if (this.isValidCoordinateInput) {
            this.applyCoordinates();
          }
        }, this.debounceDelay);
      }
    },
    // cancelInputTimeout stops the typing timer, so pending input is not applied later.
    cancelInputTimeout() {
      if (this.inputTimeout) {
        clearTimeout(this.inputTimeout);
        this.inputTimeout = null;
      }
    },
    // applyPending applies typed coordinates that differ from the current position right away, e.g. before a host
    // saves, and reports whether it did; it applies only two plain decimal numbers, never other or unchanged input.
    applyPending() {
      if (this.hasPendingInput) {
        this.applyCoordinates();
        return true;
      }

      // Plain coordinates that equal the current position need no apply, so their typing timer is not needed either.
      if (this.isValidCoordinateInput && this.isPlainCoordinateInput) {
        this.cancelInputTimeout();
      }

      return false;
    },
    // applyCoordinates emits the typed coordinates, if valid, and cancels a pending typing timer so they are applied once.
    applyCoordinates() {
      this.cancelInputTimeout();

      const coordinates = this.parsedCoordinateInput;

      if (!coordinates) {
        return;
      }

      const [lat, lng] = coordinates;

      this.$emit("update:latlng", [lat, lng]);
      this.$emit("changed", { lat: lat, lng: lng });
    },
    clearCoordinates() {
      if (this.enableUndo) {
        this.lastValidLat = this.latlng[0];
        this.lastValidLng = this.latlng[1];
      }

      this.coordinateInput = "";
      this.wasCleared = true;

      this.$emit("update:latlng", [0, 0]);
      this.$emit("changed", { lat: 0, lng: 0 });
      this.$emit("cleared", {
        lat: 0,
        lng: 0,
        previousLatitude: this.lastValidLat,
        previousLongitude: this.lastValidLng,
      });
    },
    undoClear() {
      if (this.lastValidLat !== null && this.lastValidLng !== null) {
        this.$emit("update:latlng", [this.lastValidLat, this.lastValidLng]);
        this.$emit("changed", {
          lat: this.lastValidLat,
          lng: this.lastValidLng,
        });

        this.wasCleared = false;
        this.lastValidLat = null;
        this.lastValidLng = null;
      }
    },
    pastePosition(event) {
      // Autofill the lat and lng fields if the text in the clipboard contains two float values.
      const clipboard = event.clipboardData ? event.clipboardData : window.clipboardData;

      if (!clipboard) {
        return;
      }

      // Get values from browser clipboard.
      const text = clipboard.getData("text");

      // Trim spaces before splitting by whitespace and/or commas.
      const val = text.trim().split(/[ ,]+/);

      if (val.length >= 2) {
        const lat = parseFloat(val[0]);
        const lng = parseFloat(val[1]);

        if (!isNaN(lat) && lat >= -90 && lat <= 90 && !isNaN(lng) && lng >= -180 && lng <= 180) {
          // Apply and show the pasted position once, instead of the text typed before it.
          this.cancelInputTimeout();
          this.coordinateInput = `${lat}, ${lng}`;
          this.$emit("update:latlng", [lat, lng]);
          this.$emit("changed", { lat: lat, lng: lng });

          // Prevent default action.
          event.preventDefault();
        }
      }
    },
  },
};
</script>
