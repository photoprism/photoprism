import { afterEach, describe, expect, it, vi } from "vitest";
import $api from "common/api";
import Review from "page/people/review.vue";

function review() {
  const vm = { ...Review.data(), ...Review.methods, active: true, $gettext: (s) => s, refreshFaces: vi.fn() };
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
  });

  it("keeps the running batch visible while another waits", () => {
    const vm = review();
    vm.jobs = [
      { ID: "new", State: "queued", MarkerUIDs: ["b"] },
      { ID: "old", State: "running", MarkerUIDs: ["a"] },
    ];
    expect(vm.current.ID).toBe("old");
    expect(vm.pending).toEqual(["b", "a"]);
    vm.expanded = true;
    expect(vm.visibleJobs).toHaveLength(2);
  });

  it("ignores a stale poll after a new submission and refreshes when it finishes", async () => {
    vi.useFakeTimers();
    const vm = review();
    const get = vi.spyOn($api, "get").mockResolvedValueOnce({ data: [] });
    const old = vm.readQueue();
    vm.queued({ ID: "one", State: "queued" }, ["a"]);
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
