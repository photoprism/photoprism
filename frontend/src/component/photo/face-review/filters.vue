<template>
  <div class="face-filters">
    <div class="filters-row">
      <slot name="person"></slot>
      <v-text-field
        :model-value="query"
        :label="searchLabel"
        :maxlength="255"
        class="input-file"
        density="compact"
        prepend-inner-icon="mdi-magnify"
        clearable
        hide-details
        @update:model-value="editQuery"
        @keydown.enter.prevent="update()"
        @click:prepend-inner="update()"
      ></v-text-field>
      <v-btn
        class="action-filters"
        :title="$gettext('Search Filters')"
        :aria-label="$gettext('Search Filters')"
        :aria-expanded="expanded"
        :color="expanded || filterCount ? 'highlight' : undefined"
        :variant="expanded ? 'tonal' : 'text'"
        icon
        @click="expanded = !expanded"
      >
        <v-badge :model-value="!!filterCount" :content="filterCount" color="highlight">
          <v-icon>mdi-filter-variant</v-icon>
        </v-badge>
      </v-btn>
      <slot name="queue"></slot>
    </div>

    <div v-if="expanded" class="filters-row filters-extra">
      <v-select
        item-title="text"
        item-value="value"
        class="input-year"
        :label="$gettext('Year')"
        :model-value="modelValue.year || 0"
        :items="years"
        density="compact"
        hide-details
        @update:model-value="update({ year: $event })"
      ></v-select>
      <v-select
        item-title="text"
        item-value="value"
        class="input-type"
        :label="$gettext('Type')"
        :model-value="modelValue.type || ''"
        :items="types"
        density="compact"
        hide-details
        @update:model-value="update({ type: $event })"
      ></v-select>
      <v-btn
        class="action-multiple"
        prepend-icon="mdi-account-multiple"
        :aria-pressed="!!modelValue.multiple"
        :color="modelValue.multiple ? 'highlight' : undefined"
        :variant="modelValue.multiple ? 'flat' : 'tonal'"
        @click="update({ multiple: !modelValue.multiple })"
      >
        {{ $gettext("Faces") }} ≥ 2
      </v-btn>
      <v-btn
        class="action-favorites"
        :prepend-icon="modelValue.favorite ? 'mdi-star' : 'mdi-star-outline'"
        :aria-pressed="!!modelValue.favorite"
        :color="modelValue.favorite ? 'highlight' : undefined"
        :variant="modelValue.favorite ? 'flat' : 'tonal'"
        @click="update({ favorite: !modelValue.favorite })"
      >
        {{ $gettext("Favorites") }}
      </v-btn>
      <v-btn class="action-clear-filters" variant="text" :disabled="!filterCount && !query && !modelValue.q" @click="clearFilters">
        {{ $gettext("Clear") }}
      </v-btn>
    </div>

    <div class="filters-row">
      <div class="face-order">
        <v-select
          item-title="text"
          item-value="value"
          class="input-order"
          :label="$gettext('Sort by')"
          :model-value="modelValue.order || ''"
          :items="orders"
          density="compact"
          hide-details
          @update:model-value="update({ order: $event, reverse: false })"
        ></v-select>
        <v-btn
          class="action-direction"
          variant="text"
          :aria-label="direction"
          :title="direction"
          :icon="ascending ? 'mdi-sort-ascending' : 'mdi-sort-descending'"
          @click="update({ reverse: !modelValue.reverse })"
        ></v-btn>
      </div>
      <slot></slot>
    </div>
  </div>
</template>

<script>
export default {
  name: "PPhotoFaceReviewFilters",
  props: {
    modelValue: { type: Object, required: true },
  },
  emits: ["update:modelValue"],
  data() {
    return { expanded: false, query: this.modelValue.q || "", timer: null };
  },
  computed: {
    searchLabel() {
      return [this.$gettext("File Name"), this.$gettext("Folder"), this.$gettext("Title")].join(" · ");
    },
    filterCount() {
      const { year, type, multiple, favorite } = this.modelValue;
      return [year, type, multiple, favorite].filter(Boolean).length;
    },
    years() {
      const years = (this.$config.values?.years || []).map(Number).filter((year) => year > 0);
      return [{ text: this.$gettext("All Years"), value: 0 }, ...years.map((value) => ({ text: String(value), value }))];
    },
    types() {
      return [
        { text: this.$gettext("All Media"), value: "" },
        { text: this.$gettext("Photos"), value: "photo" },
        { text: this.$gettext("Videos"), value: "video" },
      ];
    },
    orders() {
      return [
        { text: this.$gettext("Recently Added"), value: "" },
        { text: this.$gettext("Date & Time"), value: "taken" },
        { text: this.$gettext("File Name"), value: "name" },
        { text: this.$gettext("File Size"), value: "size" },
        { text: this.$gettext("Face") + " · " + this.$gettext("Size"), value: "face" },
        { text: this.$gettext("Face") + " · " + this.$gettext("Confidence"), value: "score" },
      ];
    },
    ascending() {
      return (this.modelValue.order === "name") !== !!this.modelValue.reverse;
    },
    direction() {
      return this.ascending ? this.$gettext("Sorted ascending.") : this.$gettext("Sorted descending.");
    },
  },
  beforeUnmount() {
    clearTimeout(this.timer);
  },
  methods: {
    editQuery(value) {
      this.query = value || "";
      clearTimeout(this.timer);
      if (!this.query) {
        this.update();
      } else {
        this.timer = setTimeout(() => this.update(), 400);
      }
    },
    update(changes = {}) {
      clearTimeout(this.timer);
      const next = { ...this.modelValue, ...changes, q: this.query.trim() };
      for (const key of Object.keys(next)) {
        if (!next[key]) {
          delete next[key];
        }
      }
      if (Object.keys({ ...this.modelValue, ...next }).some((key) => next[key] !== this.modelValue[key])) {
        this.$emit("update:modelValue", next);
      }
    },
    clearFilters() {
      this.query = "";
      this.update({ year: 0, type: "", favorite: false, multiple: false });
    },
  },
};
</script>

<style scoped>
.filters-row,
.face-order {
  display: flex;
  align-items: center;
  gap: 8px;
}
.filters-row {
  flex-wrap: wrap;
  margin-bottom: 6px;
}
.filters-row :deep(.input-person),
.input-file,
.face-order {
  flex: 1 1 190px;
  min-width: 0;
}
.filters-row :deep(.input-person) {
  max-width: 360px;
}
.face-order {
  gap: 0;
  max-width: 290px;
}
.input-order {
  min-width: 0;
}
.input-year,
.input-type {
  flex: 1 1 150px;
  max-width: 220px;
  min-width: 0;
}
@media (max-width: 600px) {
  .filters-row {
    gap: 4px;
  }
  .filters-row :deep(.input-person) {
    flex-basis: 100%;
    max-width: none;
  }
  .input-file {
    flex-basis: 160px;
  }
  .face-order {
    flex-basis: 180px;
    max-width: none;
  }
  .input-year,
  .input-type {
    flex-basis: 45%;
    max-width: none;
  }
  .filters-extra .v-btn {
    padding-inline: 8px;
    font-size: 0.75rem;
  }
}
</style>
