import { describe, it, expect, afterEach, vi } from "vitest";
import "../fixtures";
import routes from "app/routes";
import { $config, $session } from "app/session";

describe.each(["review", "archive"])("app/routes /%s guard", (name) => {
  const guard = routes.find((r) => r.name === name).beforeEnter;

  const acl = $config.values.acl;

  afterEach(() => {
    $config.values.acl = acl;
    vi.restoreAllMocks();
  });

  it("redirects to login when a login is required", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(true);
    const next = vi.fn();
    guard({}, {}, next);
    expect(next).toHaveBeenCalledWith({ name: "login" });
  });

  it("redirects roles that may neither delete nor view archived pictures to their default route", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    vi.spyOn($session, "getDefaultRoute").mockReturnValue("albums");
    $config.values.acl = { photos: { view: true } };
    const next = vi.fn();
    guard({}, {}, next);
    expect(next).toHaveBeenCalledWith({ name: "albums" });
  });

  it.each(["delete", "access_archived", "full_access"])("opens the page for roles with %s", (perm) => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    $config.values.acl = { photos: { [perm]: true } };
    const next = vi.fn();
    guard({}, {}, next);
    expect(next).toHaveBeenCalledWith();
  });
});
