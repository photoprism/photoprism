<script>
// PNavigationExtra is a Community Edition stub without content: editions replace it to add entries to the sidebar, to the
// sub-navigation of the settings if sub is set, and to the mobile menu if menu is set. With settings, the sidebar has that
// sub-navigation as well. If notice is set, it is part of every page and can show messages.
export default {
  name: "PNavigationExtra",
  props: {
    mini: {
      type: Boolean,
      default: false,
    },
    menu: {
      type: Boolean,
      default: false,
    },
    sub: {
      type: Boolean,
      default: false,
    },
    settings: {
      type: Boolean,
      default: false,
    },
    notice: {
      type: Boolean,
      default: false,
    },
  },
  render() {
    return null;
  },
};
</script>
