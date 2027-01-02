import { describe, it, expect, afterEach, vi } from "vitest";
import "../fixtures";
import routes from "app/routes";
import { $config, $session } from "app/session";

describe("app/routes /audit guard", () => {
  const route = routes.find((r) => r.name === "audit");
  const acl = $config.values.acl;

  // open returns the arguments that the guard passes to next.
  const open = (rules, loginRequired = false) => {
    vi.spyOn($session, "loginRequired").mockReturnValue(loginRequired);
    vi.spyOn($session, "getDefaultRoute").mockReturnValue("albums");
    $config.values.acl = rules;
    $config.values.settings.features.audit = true;
    const next = vi.fn();
    route.beforeEnter({}, {}, next);
    expect(next).toHaveBeenCalledTimes(1);

    return next.mock.calls[0];
  };

  afterEach(() => {
    $config.values.acl = acl;
    delete $config.values.settings.features.audit;
    vi.restoreAllMocks();
  });

  it("redirects to login when a login is required", () => {
    expect(open({ audit: { view: true } }, true)).toEqual([{ name: "login" }]);
  });

  it("redirects roles without permission to their default route", () => {
    expect(open({ audit: { search: true }, sessions: { view: true, audit: true } })).toEqual([{ name: "albums" }]);
    expect(open({})).toEqual([{ name: "albums" }]);
  });

  it("redirects to the default route in public mode", () => {
    vi.spyOn($config, "isPublic").mockReturnValue(true);
    expect(open({ audit: { full_access: true } })).toEqual([{ name: "albums" }]);
  });

  it("redirects to the default route if the page is turned off", () => {
    vi.spyOn($config, "feature").mockImplementation((name) => name !== "audit");
    expect(open({ audit: { full_access: true } })).toEqual([{ name: "albums" }]);
  });

  it.each([{ audit: { view: true } }, { audit: { full_access: true } }])("opens the page with %j", (rules) => {
    expect(open(rules)).toEqual([]);
  });
});
