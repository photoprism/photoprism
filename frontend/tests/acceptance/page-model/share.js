import { ClientFunction, t } from "testcafe";

// installShare installs the test double before the app detects browser capabilities.
function installShare(support) {
  const state = { calls: [], outcomes: [] };
  window.viewerShareTest = state;
  Object.defineProperty(navigator, "canShare", {
    configurable: true,
    value: support === "missing" ? undefined : ({ files }) => support === "yes" && files.length === 1 && files[0] instanceof File,
  });
  Object.defineProperty(navigator, "share", {
    configurable: true,
    value: ({ files }) => {
      const file = files[0];
      state.calls.push({ count: files.length, name: file.name, type: file.type, size: file.size, sameFile: file === state.previousFile });
      state.previousFile = file;
      const outcome = state.outcomes.shift();
      return outcome ? Promise.reject(new DOMException(outcome, outcome)) : Promise.resolve();
    },
  });
}

// shareClientScript provides a reusable TestCafe client script for Web Share.
export function shareClientScript(support = "yes") {
  return { content: `(${installShare.toString()})(${JSON.stringify(support)});` };
}

// setShareOutcomes queues browser share errors for the current page.
export const setShareOutcomes = ClientFunction((...outcomes) => {
  window.viewerShareTest.outcomes = outcomes;
});

// shareCalls returns the recorded File handoffs without transferring their contents.
export const shareCalls = ClientFunction(() => window.viewerShareTest.calls);

// shareCallCount allows assertions to wait for the asynchronous handoff.
export const shareCallCount = ClientFunction(() => window.viewerShareTest.calls.length);

// expectSharedFile checks the count and exact metadata of the last file handed off.
export async function expectSharedFile(name, type, count = 1) {
  await t.expect(shareCallCount()).eql(count);
  const last = (await shareCalls()).at(-1);
  await t.expect(last.count).eql(1).expect(last.name).eql(name).expect(last.type).eql(type).expect(last.size).gt(0);
}

// shareWindowSize reads the viewport dimensions before a fixture resizes it.
export const shareWindowSize = ClientFunction(() => [window.innerWidth, window.innerHeight]);

// shareRequestPaths reads the browser's real Share fetches, excluding playback and preview loads.
export const shareRequestPaths = ClientFunction(() => performance.getEntriesByType("resource")
  .filter((entry) => entry.initiatorType === "fetch")
  .map((entry) => new URL(entry.name))
  .filter((url) => url.pathname.startsWith("/api/v1/t/") || url.pathname.startsWith("/api/v1/videos/"))
  .map((url) => url.pathname));

// controlShareFetch can hold a real share request or simulate its failure for recovery tests.
export const controlShareFetch = ClientFunction(({ video = false, fail = false } = {}) => {
  const fetch = window.fetch.bind(window);
  const state = window.viewerShareTest;
  const hold = fail ? null : new Promise((resolve) => {
    state.release = resolve;
  });
  window.fetch = (input, options) => {
    const url = new URL(input, location.href);
    const matches = video
      ? url.pathname.startsWith("/api/v1/videos/")
      : url.pathname.startsWith("/api/v1/t/");
    if (!matches) {
      return fetch(input, options);
    }
    return fail ? Promise.resolve(new Response(null, { status: 500 })) : hold.then(() => fetch(input, options));
  };
});

// releaseShareFetch lets a held share request reach the server.
export const releaseShareFetch = ClientFunction(() => window.viewerShareTest.release());
