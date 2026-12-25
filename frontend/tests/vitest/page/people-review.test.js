import { afterEach, describe, expect, it, vi } from "vitest";
import $api from "common/api";
import Review from "page/people/review.vue";

function review() {
  const vm = { ...Review.data(), ...Review.methods, active: true, $vuetify: { display: { smAndDown: false } }, $gettext: (s) => s, refreshFaces: vi.fn() };
  for (const [name, read] of Object.entries(Review.computed)) {
    Object.defineProperty(vm, name, { get: () => read.call(vm) });
  }
  return vm;
}

describe("Review Faces", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("keeps a selected photo scope distinct from an empty library filter", () => {
    const vm = review();
    vm.$route = { query: { selection: "1" } };
    vm.$clipboard = { selection: ["a", "a", "b"] };
    expect(vm.photos).toEqual(["a", "b"]);
    vm.$clipboard.selection = [];
    expect(vm.selectedOnly).toBe(true);
    expect(vm.photos).toEqual([]);
    for (const selection of [undefined, null, "", "0", ["1"], ["1", "1"]]) {
      vm.$route.query = { selection };
      expect(vm.selectedOnly).toBeNull();
    }
    vm.$route.query = {};
    expect(vm.selectedOnly).toBe(false);
  });

  it("keeps a group link separate from the library and returns to the same New view", () => {
    const vm = review();
    const cluster = "ABCDEF234567ABCDEF234567ABCDEFGH";
    vm.$route = { query: { cluster: cluster.toLowerCase(), hidden: "yes" } };
    expect(vm.cluster).toBe(cluster);
    expect(vm.groupsRoute).toEqual({ name: "people_faces", query: { hidden: "yes" } });
    expect(vm.photos).toEqual([]);
    for (const invalid of ["", null, "bad", [cluster, cluster]]) {
      vm.$route.query = { cluster: invalid };
      expect(vm.cluster).toBeNull();
    }
    vm.$route.query = {};
    expect(vm.cluster).toBe("");
    expect(vm.groupsRoute.query).toEqual({});
  });

  it("keeps the running batch visible while another waits", () => {
    const vm = review();
    vm.jobs = [
      { ID: "new", State: "queued", MarkerUIDs: ["b"] },
      { ID: "old", State: "running", MarkerUIDs: ["a"] },
    ];
    expect(vm.current.ID).toBe("old");
    expect(vm.pending).toEqual(["b", "a"]);
    expect(vm.visibleJobs.map((job) => job.ID)).toEqual(["old", "new"]);
    expect(vm.badge).toBe(2);
    expect(vm.exclude).toBe("new,old");
  });

  it("opens skipped faces from the queue with fresh data and clears the previous scope", () => {
    const vm = review();
    const job = { ID: "b000000000000001", State: "done", Skipped: 1 };
    vm.$route = { query: { cluster: "ABCDEF234567ABCDEF234567ABCDEFGH" } };
    vm.$router = { push: vi.fn() };
    vm.mobileOpen = true;
    vm.reviewed = ["previous"];
    vm.jobs = [job];
    expect(vm.badgeColor).toBe("warning");
    expect(vm.statusIcon(job)).toBe("mdi-alert-circle-outline");
    vm.reviewSkipped(job);
    expect(vm.mobileOpen).toBe(false);
    expect(vm.reviewed).toEqual([]);
    expect(vm.$router.push).toHaveBeenCalledWith({ name: "people_review", query: { skipped: job.ID } });
    vm.$route.query = { skipped: job.ID };
    expect(vm.skipped).toBe(job.ID);
    for (const invalid of ["", "bad", null, [job.ID, job.ID]]) {
      vm.$route.query.skipped = invalid;
      expect(vm.skipped).toBeNull();
    }
  });

  it("reloads once for an entirely skipped selection without polling a completed batch", () => {
    vi.useFakeTimers();
    const vm = review();
    vm.queued({ ID: "stale", State: "done", Changed: 0, Skipped: 2 });
    expect(vm.refreshFaces).toHaveBeenCalledOnce();
    expect(vm.pending).toEqual([]);
    expect(vm.exclude).toBe("");
    expect(vi.getTimerCount()).toBe(0);
  });

  it("remembers the desktop rail independently of the temporary mobile drawer", () => {
    const vm = review();
    vm.setExpanded(false);
    expect(review().collapsed).toBe(true);
    vm.$vuetify.display.smAndDown = true;
    vm.setExpanded(true);
    expect(vm.mobileOpen).toBe(true);
    expect(review().collapsed).toBe(true);
    vm.setExpanded(false);
    expect(vm.mobileOpen).toBe(false);
    vm.$vuetify.display.smAndDown = false;
    vm.setExpanded(true);
    expect(review().collapsed).toBe(false);
  });

  it("only excludes batches from this pass and releases them on refresh", async () => {
    vi.useFakeTimers();
    const vm = review();
    const older = { ID: "previous", Action: "assign", State: "done", Changed: 1 };
    const pending = { ID: "recent", Action: "reject", State: "queued", MarkerUIDs: ["a", "b"] };
    const get = vi.spyOn($api, "get").mockResolvedValue({ data: [older] });
    await vm.readQueue();
    expect(vm.exclude).toBe("");
    vm.queued(pending);
    expect(vm.refreshKey).toBe(0);
    expect(vm.refreshFaces).not.toHaveBeenCalled();
    expect(vm.exclude).toBe("recent");
    get.mockResolvedValue({ data: [{ ...pending, State: "done", Changed: 1, Skipped: 1 }, older] });
    await vm.readQueue();
    expect(vm.pending).toEqual([]);
    expect(vm.exclude).toBe("recent");
    vm.reviewed = [];
    await vm.readQueue();
    expect(vm.exclude).toBe("");
    vm.queued({ ID: "undo", Action: "undo", State: "queued", MarkerUIDs: ["b"] });
    expect(vm.exclude).toBe("");
    expect(vm.pending).toEqual(["b"]);
    vm.stopPolling();
  });

  it("ignores a stale poll after a new submission and refreshes when it finishes", async () => {
    vi.useFakeTimers();
    const vm = review();
    const get = vi.spyOn($api, "get").mockResolvedValueOnce({ data: [] });
    const old = vm.readQueue();
    vm.queued({ ID: "one", State: "queued", MarkerUIDs: ["a"] });
    await old;
    expect(vm.pending).toEqual(["a"]);
    expect(vm.refreshFaces).not.toHaveBeenCalled();
    get.mockResolvedValueOnce({ data: [{ ID: "one", State: "done", CanUndo: true }] });
    await vm.readQueue();
    expect(vm.pending).toEqual([]);
    expect(vm.refreshFaces).toHaveBeenCalledOnce();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("queues an undo once and leaves other actions available", async () => {
    vi.useFakeTimers();
    const vm = review();
    const post = vi.spyOn($api, "post").mockResolvedValue({ data: { ID: "undo", State: "queued" } });
    const job = { ID: "one", State: "done", CanUndo: true };
    vm.jobs = [job];
    await Promise.all([vm.undo(job), vm.undo(job)]);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith("face-review/jobs/one/undo");
    expect(job.CanUndo).toBe(false);
    expect(vm.current.ID).toBe("undo");
    vm.stopPolling();
    expect(vi.getTimerCount()).toBe(0);
  });
});
