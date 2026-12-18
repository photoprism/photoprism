import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import PMetaLocationDialog from "component/meta/location/dialog.vue";

// deferred returns a promise together with the functions that settle it, so a test controls the order of responses.
const deferred = () => {
  let resolve, reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
};

// place returns a reverse lookup response for a place with the given label.
const place = (label) => ({ data: { place: { label } } });

describe("PMetaLocationDialog", () => {
  let wrapper;
  let requests;
  let consoleError;

  beforeEach(() => {
    requests = [];
    consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    wrapper = mount(PMetaLocationDialog, {
      props: { visible: false, latlng: [0, 0] },
      global: {
        mocks: {
          $api: {
            get: vi.fn(() => {
              const d = deferred();
              requests.push(d);
              return d.promise;
            }),
          },
          $view: { enter: vi.fn(), leave: vi.fn() },
        },
      },
    });
  });

  afterEach(() => {
    wrapper.unmount();
    consoleError.mockRestore();
  });

  describe("fetchLocationInfo", () => {
    it("shows the place of a single lookup and ends loading once it completes", async () => {
      wrapper.vm.fetchLocationInfo(52.52, 13.405);
      expect(wrapper.vm.locationLoading).toBe(true);
      expect(wrapper.vm.$api.get).toHaveBeenCalledWith("places/reverse?lat=52.52&lng=13.405");

      requests[0].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location.place.label).toBe("Berlin");
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("keeps loading until the newest lookup completes when an older one completes first", async () => {
      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);
      wrapper.vm.fetchLocationInfo(52.52, 13.405);

      requests[0].resolve(place("Paris"));
      await flushPromises();

      expect(wrapper.vm.location).toBeNull();
      expect(wrapper.vm.locationLoading).toBe(true);

      requests[1].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location.place.label).toBe("Berlin");
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("keeps the place of the newest lookup when an older one completes last", async () => {
      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);
      wrapper.vm.fetchLocationInfo(52.52, 13.405);

      requests[1].resolve(place("Berlin"));
      await flushPromises();
      requests[0].resolve(place("Paris"));
      await flushPromises();

      expect(wrapper.vm.location.place.label).toBe("Berlin");
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("ignores an older lookup that fails while the newest one is pending", async () => {
      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);
      wrapper.vm.fetchLocationInfo(52.52, 13.405);

      requests[0].reject(new Error("network error"));
      await flushPromises();

      expect(consoleError).toHaveBeenCalledTimes(1);
      expect(wrapper.vm.locationLoading).toBe(true);

      requests[1].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location.place.label).toBe("Berlin");
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("ignores an older lookup that fails after the newest one completed", async () => {
      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);
      wrapper.vm.fetchLocationInfo(52.52, 13.405);

      requests[1].resolve(place("Berlin"));
      await flushPromises();
      requests[0].reject(new Error("network error"));
      await flushPromises();

      expect(wrapper.vm.location.place.label).toBe("Berlin");
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("clears the place when the newest lookup fails", async () => {
      wrapper.vm.fetchLocationInfo(52.52, 13.405);
      requests[0].resolve(place("Berlin"));
      await flushPromises();
      expect(wrapper.vm.location.place.label).toBe("Berlin");

      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);
      requests[1].reject(new Error("network error"));
      await flushPromises();

      expect(wrapper.vm.location).toBeNull();
      expect(wrapper.vm.locationLoading).toBe(false);
      expect(consoleError).toHaveBeenCalled();
    });

    it("ignores a lookup that completes after the location was cleared", async () => {
      wrapper.vm.fetchLocationInfo(52.52, 13.405);
      wrapper.vm.onLocationCleared();

      requests[0].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location).toBeNull();
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("ignores a lookup that completes after the dialog was closed", async () => {
      wrapper.vm.fetchLocationInfo(52.52, 13.405);
      wrapper.vm.afterLeave();

      requests[0].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location).toBeNull();
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("ignores a lookup of a previous opening once the dialog was opened again", async () => {
      wrapper.vm.fetchLocationInfo(52.52, 13.405);
      wrapper.vm.afterLeave();
      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);

      requests[0].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location).toBeNull();
      expect(wrapper.vm.locationLoading).toBe(true);

      requests[1].resolve(place("Paris"));
      await flushPromises();

      expect(wrapper.vm.location.place.label).toBe("Paris");
      expect(wrapper.vm.locationLoading).toBe(false);
    });

    it("ignores a lookup started before the location was cleared once a new lookup runs", async () => {
      wrapper.vm.fetchLocationInfo(52.52, 13.405);
      wrapper.vm.onLocationCleared();
      wrapper.vm.fetchLocationInfo(48.8566, 2.3522);

      requests[0].resolve(place("Berlin"));
      await flushPromises();

      expect(wrapper.vm.location).toBeNull();
      expect(wrapper.vm.locationLoading).toBe(true);
    });
  });
});
