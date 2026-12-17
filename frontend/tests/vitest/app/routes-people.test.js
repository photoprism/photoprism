import { describe, it, expect, afterEach, vi } from "vitest";
import "../fixtures";
import routes from "app/routes";
import { $config, $session } from "app/session";

const peopleGuard = routes.find((r) => r.name === "people").beforeEnter;
const values = $config.values;

// runGuard calls the People guard after a navigation from another page and resolves with the argument passed to next.
function runGuard({
  people = 0,
  peopleFeature = true,
  search = true,
  manage = false,
  albums = true,
  viewAlbums = true,
  defaultRoute = "browse",
  from = "albums",
} = {}) {
  vi.spyOn($config, "load").mockResolvedValue();
  $config.values = { ...values, count: { ...values?.count, people } };
  vi.spyOn($config, "allow").mockImplementation((resource, action) => {
    if (resource === "people" && action === "search") {
      return search;
    }
    if (resource === "people" && action === "manage") {
      return manage;
    }
    if (resource === "albums" && action === "view") {
      return viewAlbums;
    }
    return true;
  });
  vi.spyOn($config, "feature").mockImplementation((name) => {
    if (name === "people") {
      return peopleFeature;
    }
    if (name === "albums") {
      return albums;
    }
    return true;
  });
  vi.spyOn($session, "getDefaultRoute").mockReturnValue(defaultRoute);

  return new Promise((resolve) => {
    peopleGuard({ name: "people" }, { name: from }, (arg) => resolve(arg));
  });
}

describe("app/routes /people guard", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    $config.values = values;
  });

  it("opens the people page when people exist", async () => {
    expect(await runGuard({ people: 3 })).toBeUndefined();
  });
  it("opens new faces for roles that may manage people", async () => {
    expect(await runGuard({ manage: true })).toEqual({ name: "people_faces" });
  });
  it("opens albums when they are enabled and visible", async () => {
    expect(await runGuard()).toEqual({ name: "albums" });
  });
  it("opens the default route while albums are disabled", async () => {
    expect(await runGuard({ albums: false })).toEqual({ name: "browse" });
  });
  it("opens the default route when albums may not be viewed", async () => {
    expect(await runGuard({ viewAlbums: false, defaultRoute: "settings" })).toEqual({ name: "settings" });
  });
  it("opens the people page when the default route is the current page", async () => {
    expect(await runGuard({ albums: false, from: "browse" })).toBeUndefined();
  });
  it("opens the people page when it is the default route", async () => {
    expect(await runGuard({ albums: false, defaultRoute: "people" })).toBeUndefined();
  });
  it("opens albums while the people feature is disabled", async () => {
    expect(await runGuard({ people: 3, manage: true, peopleFeature: false, from: "browse" })).toEqual({ name: "albums" });
  });
  it("opens albums when people may not be searched", async () => {
    expect(await runGuard({ people: 3, manage: true, search: false, from: "browse" })).toEqual({ name: "albums" });
  });
  it("opens the default route when neither people nor albums may be seen", async () => {
    expect(await runGuard({ people: 3, peopleFeature: false, albums: false, defaultRoute: "settings" })).toEqual({ name: "settings" });
  });
  it("stays on the current page when people may not be seen and it is the default route", async () => {
    expect(await runGuard({ people: 3, peopleFeature: false, albums: false, from: "browse" })).toBe(false);
  });
  it("stays on the current page when people may not be seen and they are the default route", async () => {
    expect(await runGuard({ people: 3, search: false, albums: false, defaultRoute: "people" })).toBe(false);
  });
  it("opens the people page from another people tab", async () => {
    expect(await runGuard({ manage: true, from: "people_faces" })).toBeUndefined();
  });
  it("opens the people page from the start location", async () => {
    expect(await runGuard({ people: 3, peopleFeature: false, from: null })).toBeUndefined();
  });
});
