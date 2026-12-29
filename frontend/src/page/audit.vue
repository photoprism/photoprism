<template>
  <div class="p-page p-page-audit"></div>
</template>
<script>
// PPageAudit is a Community Edition stub: the audit page only exists as an
// overlay of other editions, so it redirects to the user's default route.
export default {
  name: "PPageAudit",
  created() {
    this.$router.replace({ name: this.$session.getDefaultRoute() });
  },
  mounted() {
    this.$view.enter(this);
  },
  unmounted() {
    this.$view.leave(this);
  },
};
</script>
