import { describe, it, expect, afterEach, vi } from "vitest";
import "../fixtures";
import routes from "app/routes";
import { $config, $session } from "app/session";

const errorsGuard = routes.find((r) => r.name === "errors").beforeEnter;

describe("app/routes /errors guard", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("redirects to login when a login is required", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(true);
    const next = vi.fn();
    errorsGuard({}, {}, next);
    expect(next).toHaveBeenCalledWith({ name: "login" });
  });

  it("redirects roles that may not access logs to their default route", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    vi.spyOn($session, "getDefaultRoute").mockReturnValue("albums");
    vi.spyOn($config, "feature").mockReturnValue(true);
    const deny = vi.spyOn($config, "deny").mockReturnValue(true);
    const next = vi.fn();
    errorsGuard({}, {}, next);
    expect(deny).toHaveBeenCalledWith("logs", "access_all");
    expect(next).toHaveBeenCalledWith({ name: "albums" });
  });

  it("redirects to the default route while logs are disabled", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    vi.spyOn($session, "getDefaultRoute").mockReturnValue("browse");
    vi.spyOn($config, "deny").mockReturnValue(false);
    const feature = vi.spyOn($config, "feature").mockImplementation((name) => name !== "logs");
    const next = vi.fn();
    errorsGuard({}, {}, next);
    expect(feature).toHaveBeenCalledWith("logs");
    expect(next).toHaveBeenCalledWith({ name: "browse" });
  });

  it("opens the errors page while logs are enabled for roles that may access logs", () => {
    vi.spyOn($session, "loginRequired").mockReturnValue(false);
    vi.spyOn($config, "deny").mockReturnValue(false);
    vi.spyOn($config, "feature").mockReturnValue(true);
    const next = vi.fn();
    errorsGuard({}, {}, next);
    expect(next).toHaveBeenCalledWith();
  });
});
