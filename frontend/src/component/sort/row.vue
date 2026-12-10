<template>
  <div class="action-menu__row d-flex align-center rounded" :class="{ 'action-menu__row--active': active }">
    <v-list-item
      :title="item.text"
      :prepend-icon="item.icon"
      role="button"
      :aria-pressed="active"
      :active="active"
      :data-sort="item.value"
      color="primary"
      class="flex-grow-1"
      @click="$emit('choose')"
    ></v-list-item>
    <v-btn
      v-for="reversed in directions"
      :key="String(reversed)"
      :icon="arrowIcon(item.value, reversed)"
      :aria-label="directionLabel(reversed)"
      :title="directionLabel(reversed)"
      :aria-pressed="active && isReversed === reversed"
      :data-direction="reversed ? 'reversed' : 'default'"
      :data-sort="item.value"
      :variant="active && isReversed === reversed ? 'tonal' : 'plain'"
      :color="active && isReversed === reversed ? 'primary' : undefined"
      size="small"
      density="compact"
      @click.stop="$emit('choose', reversed)"
    ></v-btn>
  </div>
</template>
<script>
import { naturalSuffix, orderKey, selectSort, sortArrowIcon, sortLabel, sortReversed } from "common/sort";

// PSortRow renders one sort option with its two direction arrows, shared by the sort menu and the form sort select.
export default {
  name: "PSortRow",
  props: {
    item: { type: Object, required: true },
    modelValue: { type: String, default: "" },
  },
  emits: ["choose"],
  computed: {
    // active reports whether the row is the option of the current order.
    active() {
      return orderKey(this.modelValue) === this.item.value;
    },
    // directions lists the arrows of the row, up ("-desc") before down ("-asc"), as whether each one reverses the
    // option's default; an option without a direction such as random has none.
    directions() {
      const natural = naturalSuffix(this.item.value);
      return natural ? [natural === "asc", natural === "desc"] : [];
    },
    // isReversed reports whether the current order is the reverse of what its option describes.
    isReversed() {
      return sortReversed(this.modelValue);
    },
  },
  methods: {
    arrowIcon: sortArrowIcon,
    // directionLabel describes the result of selecting a direction arrow.
    directionLabel(reversed) {
      return sortLabel(selectSort(this.modelValue, this.item, reversed), this.item);
    },
  },
};
</script>
