// inertWhenClosed makes the content of a closed menu inert, so that a pointer resting over a hover menu
// while it closes cannot open it again; Vuetify leaves the content of hover menus interactive.
export function inertWhenClosed(menu, open) {
  const content = menu?.contentEl;
  if (!open && content instanceof HTMLElement) {
    content.inert = true;
  }
}
