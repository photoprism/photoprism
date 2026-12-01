import { describe, it, expect, afterEach, vi } from "vitest";
import "../fixtures";
import routes from "app/routes";
import { $config, $session } from "app/session";

const reviewGuard = routes.find((r) => r.name === "review").beforeEnter;

describe("app/routes /review guard", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("redirects to login when a login is required", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(true);
    const next = vi.fn();
    reviewGuard({}, {}, next);
    expect(next).toHaveBeenCalledWith({ name: "login" });
  });

  it("redirects roles that may not delete pictures to their default route", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    vi.spyOn($session, "getDefaultRoute").mockReturnValue("albums");
    const deny = vi.spyOn($config, "deny").mockReturnValue(true);
    const next = vi.fn();
    reviewGuard({}, {}, next);
    expect(deny).toHaveBeenCalledWith("photos", "delete");
    expect(next).toHaveBeenCalledWith({ name: "albums" });
  });

  it("opens the review page for roles that may delete pictures", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    vi.spyOn($config, "deny").mockReturnValue(false);
    const next = vi.fn();
    reviewGuard({}, {}, next);
    expect(next).toHaveBeenCalledWith();
  });
});
