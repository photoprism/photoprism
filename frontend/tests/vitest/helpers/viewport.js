import { onTestFinished } from "vitest";

const widthQuery = /^\(\s*(min|max)-width:\s*(\d+(?:\.\d+)?)px\s*\)$/;

// matchesWidth evaluates a single min-width or max-width query against the window width, or returns null.
export function matchesWidth(query, width) {
  const m = String(query).trim().match(widthQuery);
  if (!m) {
    return null;
  }
  const px = Number(m[2]);
  return m[1] === "min" ? width >= px : width <= px;
}

// setViewportWidth resizes the window for one test and updates the Vuetify display breakpoints.
// jsdom answers media queries for a fixed 1024px screen, so width queries follow window.innerWidth here.
export function setViewportWidth(display, width) {
  const previousWidth = window.innerWidth;
  const previousMatchMedia = window.matchMedia;

  window.matchMedia = (query) => {
    const matches = matchesWidth(query, window.innerWidth);
    if (matches === null) {
      return previousMatchMedia.call(window, query);
    }
    return { matches, media: query, onchange: null, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false };
  };
  window.innerWidth = width;
  display.update();

  onTestFinished(() => {
    window.innerWidth = previousWidth;
    window.matchMedia = previousMatchMedia;
    display.update();
  });
}
