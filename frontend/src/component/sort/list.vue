<template>
  <v-list role="group" :aria-label="$gettext('Sort Order')" bg-color="navigation" density="compact" slim nav class="action-menu__list p-sort-menu__list" :class="listClass">
    <p-sort-row
      v-for="item in options"
      :key="item.value"
      :item="item"
      :model-value="modelValue"
      @choose="(reversed) => $emit('choose', item, reversed)"
    ></p-sort-row>
  </v-list>
</template>
<script>
import PSortRow from "component/sort/row.vue";

// PSortList renders the sort options with their direction arrows inside a menu, for the toolbar sort menu and the form sort select.
export default {
  name: "PSortList",
  components: { PSortRow },
  props: {
    options: { type: Array, required: true },
    modelValue: { type: String, default: "" },
    listClass: { type: String, default: "" },
  },
  emits: ["choose"],
};
</script>
