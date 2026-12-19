<template>
  <v-text-field
    ref="field"
    v-model="coordinateInput"
    :disabled="disabled"
    :hide-details="hideDetails"
    :label="label"
    :placeholder="placeholder"
    :persistent-placeholder="persistentPlaceholder"
    :density="density"
    :validate-on="validateOn"
    :rules="[() => !coordinateInput || isValidCoordinateInput || $gettext('Invalid')]"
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
// positionNumber matches an unsigned decimal; only a negative exponent is allowed, as in the field's own "1e-7",
// so that an E directly after a number is read as the east letter.
const positionNumber = "((?:\\d+(?:\\.\\d*)?|\\.\\d+)(?:[eE]-\\d+)?)";
const positionDegreeSign = "(?:°|º|deg)";
const positionDegreeSignRe = new RegExp(positionDegreeSign, "i");
const positionDegree = `(?:\\s*${positionDegreeSign})?`;
const positionDms =
  `(\\d+(?:\\.\\d+)?)(?:\\s*${positionDegreeSign}\\s*|\\s+)` +
  "(\\d+(?:\\.\\d+)?)(?:\\s*['′]\\s*|\\s+)(\\d+(?:\\.\\d+)?)(?:\\s*(?:\"|″|''))?";

// positionForms returns the patterns of one coordinate value, degrees, minutes and seconds first, each with the
// letter before or after it.
const positionForms = (letters) => [
  { dms: true, letterFirst: true, re: new RegExp(`\\s*([${letters}])\\s*${positionDms}`, "iy") },
  { dms: true, letterFirst: false, re: new RegExp(`\\s*${positionDms}\\s*([${letters}])`, "iy") },
  { dms: false, letterFirst: true, re: new RegExp(`\\s*([${letters}])\\s*([-+]?)${positionNumber}${positionDegree}`, "iy") },
  { dms: false, letterFirst: false, re: new RegExp(`\\s*([-+]?)${positionNumber}${positionDegree}(?:\\s*([${letters}]))?`, "iy") },
];

// positionAxes lists the letter that makes a value negative, the range, and the patterns of each coordinate.
const positionAxes = [
  { negative: "S", max: 90, forms: positionForms("NS") },
  { negative: "W", max: 180, forms: positionForms("EW") },
];

// parsePositionValue parses one coordinate of an axis at the given position of the text, and returns its signed
// value, where it ends, whether it has a letter or a degree sign, and whether it is a whole number of degrees without
// a letter after it, which minutes may follow, or null if the text does not hold a valid value there.
function parsePositionValue(text, pos, axis) {
  for (const form of axis.forms) {
    form.re.lastIndex = pos;
    const m = form.re.exec(text);

    if (!m) {
      continue;
    }

    let letter, value, number;

    if (form.dms) {
      const [deg, min, sec] = form.letterFirst ? [m[2], m[3], m[4]] : [m[1], m[2], m[3]];
      letter = form.letterFirst ? m[1] : m[4];
      // Rounding to 7 decimals (about 1 cm) removes the floating-point noise of the sum.
      value = Math.round((parseFloat(deg) + parseFloat(min) / 60 + parseFloat(sec) / 3600) * 1e7) / 1e7;
    } else {
      let sign;
      [sign, number] = form.letterFirst ? [m[2], m[3]] : [m[1], m[2]];
      letter = form.letterFirst ? m[1] : m[3];
      value = parseFloat(number);

      if (sign === "-") {
        if (letter) {
          return null;
        }

        value = -value;
      }
    }

    if (letter && letter.toUpperCase() === axis.negative) {
      value = -value;
    }

    if (!Number.isFinite(value) || Math.abs(value) > axis.max) {
      return null;
    }

    const degree = !form.dms && positionDegreeSignRe.test(m[0]);

    return {
      value,
      end: form.re.lastIndex,
      letter: Boolean(letter),
      degree,
      wholeDegrees: degree && (!letter || form.letterFirst) && /^\d+$/.test(number),
    };
  }

  return null;
}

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
      type: [Boolean, String],
      default: "auto",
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
    // Partly typed coordinates are invalid at almost every keystroke, so the field validates first on blur or save.
    validateOn: {
      type: String,
      default: "invalid-input",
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
      return this.parsePosition(this.coordinateInput);
    },
    isValidCoordinateInput() {
      return this.parsedCoordinateInput !== null;
    },
    // hasPendingInput reports whether the field holds typed coordinates that differ from the current position.
    hasPendingInput() {
      const coordinates = this.parsedCoordinateInput;

      if (!coordinates) {
        return false;
      }

      return coordinates[0] !== Number(this.latlng[0]) || coordinates[1] !== Number(this.latlng[1]);
    },
    showUndoButton() {
      return this.enableUndo && this.wasCleared && this.lastValidLat !== null && this.lastValidLng !== null;
    },
  },
  watch: {
    // Hosts pass a new array on every render, so the typed text is replaced only when the position changes, and
    // not when it already shows the new position, so that applying it does not reformat the text under the cursor.
    latlng(next, prev) {
      if (prev && next[0] === prev[0] && next[1] === prev[1]) {
        return;
      }

      if (!this.showsPosition(next)) {
        this.updateCoordinateInput();
      }
    },
    // Deleting or restoring mixed values keeps the position [0, 0], so the typed text is reset here instead, unless
    // it already reads as the position, as when batch edit marks an applied position as changed.
    isDeleted() {
      if (!this.showsPosition(this.latlng)) {
        this.resetCoordinateInput();
      }
    },
    isMixed() {
      if (!this.showsPosition(this.latlng)) {
        this.resetCoordinateInput();
      }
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
        // The timer applies only a pair with a comma or a letter on each value; other forms need Enter, Save or Confirm.
        this.inputTimeout = setTimeout(() => {
          if (this.parsePositionParts(this.coordinateInput)?.complete) {
            this.applyCoordinates();
          }
        }, this.debounceDelay);
      }
    },
    // showsPosition reports whether the typed text is a complete pair that reads as the given position, other than
    // 0, 0 (no position); other forms are shown as decimals once applied, so the field shows how they were read.
    showsPosition(latlng) {
      const parts = this.parsePositionParts(this.coordinateInput);
      const lat = Number(latlng?.[0]);
      const lng = Number(latlng?.[1]);

      if (!parts?.complete || (lat === 0 && lng === 0)) {
        return false;
      }

      return parts.position[0] === lat && parts.position[1] === lng;
    },
    // resetCoordinateInput discards typed text and its typing timer and shows the current position again.
    resetCoordinateInput() {
      this.cancelInputTimeout();
      this.updateCoordinateInput();
    },
    // cancelInputTimeout stops the typing timer, so pending input is not applied later.
    cancelInputTimeout() {
      if (this.inputTimeout) {
        clearTimeout(this.inputTimeout);
        this.inputTimeout = null;
      }
    },
    // applyPending applies typed coordinates that differ from the current position right away, e.g. before a host
    // saves, and reports whether it did; it never applies invalid or unchanged input.
    applyPending() {
      if (this.hasPendingInput) {
        this.applyCoordinates();
        return true;
      }

      // Coordinates that equal the current position need no apply, so their typing timer is not needed either.
      if (this.isValidCoordinateInput) {
        this.cancelInputTimeout();
      }

      return false;
    },
    // applyCoordinates emits the typed coordinates, if valid, and cancels a pending typing timer so they are applied once.
    // Text that does not parse is validated instead, so Enter shows "Invalid" without waiting for blur.
    applyCoordinates() {
      this.cancelInputTimeout();

      const coordinates = this.parsedCoordinateInput;

      if (!coordinates) {
        this.$refs.field?.validate?.();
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
      // Autofill the position if the text in the clipboard is a position.
      const clipboard = event.clipboardData ? event.clipboardData : window.clipboardData;

      if (!clipboard) {
        return;
      }

      const position = this.parsePosition(clipboard.getData("text"));

      if (position) {
        const [lat, lng] = position;

        // Apply and show the pasted position once, instead of the text typed before it.
        this.cancelInputTimeout();
        this.coordinateInput = `${lat}, ${lng}`;
        this.$emit("update:latlng", [lat, lng]);
        this.$emit("changed", { lat: lat, lng: lng });

        // Prevent default action.
        event.preventDefault();
      }
    },
    // parsePosition returns [lat, lng] for text holding two coordinates as parsePositionParts reads them, or null.
    parsePosition(text) {
      return this.parsePositionParts(text)?.position ?? null;
    },
    // parsePositionParts reads decimal degrees with an optional sign and degree sign, or degrees, minutes and seconds,
    // with an N/S or E/W letter that sets the sign; commas or whitespace separate the values. It returns the position
    // and whether it is a complete pair (a comma or a letter on each value, as the timer requires), or null.
    parsePositionParts(text) {
      if (typeof text !== "string") {
        return null;
      }

      const first = parsePositionValue(text, 0, positionAxes[0]);

      if (!first) {
        return null;
      }

      const separator = /[\s,]*/y;
      separator.lastIndex = first.end;
      const comma = separator.exec(text)[0].includes(",");

      // Without a separator, a letter or mark must divide the values, so that "1.52.3" is not read as two numbers.
      if (separator.lastIndex === first.end && /[\d.]$/.test(text.slice(0, first.end)) && /^[\d.+-]/.test(text.slice(first.end))) {
        return null;
      }

      const second = parsePositionValue(text, separator.lastIndex, positionAxes[1]);

      if (!second || text.slice(second.end).trim() !== "") {
        return null;
      }

      // An unsigned number below 60 after whole degrees, such as "48°51", is the minutes of one value being typed.
      const minutes = !second.letter && !second.degree && !/[-+]/.test(text[separator.lastIndex]) && second.value < 60;

      if (first.wholeDegrees && !comma && minutes) {
        return null;
      }

      return { position: [first.value, second.value], complete: comma || (first.letter && second.letter) };
    },
  },
};
</script>
