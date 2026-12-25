import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { config, mount, flushPromises } from "@vue/test-utils";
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

  describe("search", () => {
    let dialog;

    afterEach(() => {
      dialog?.unmount();
      vi.useRealTimers();
    });

    it("selects the first match on Enter", async () => {
      vi.useFakeTimers();
      const results = [
        { id: "de:1", name: "Berlin, Germany", lat: 52.52, lng: 13.405 },
        { id: "us:2", name: "Berlin, New Hampshire", lat: 44.4687, lng: -71.1851 },
      ];
      const get = vi.fn((url) => Promise.resolve(url === "places/search" ? { data: results } : place("Berlin")));
      dialog = mount(PMetaLocationDialog, {
        attachTo: document.body,
        props: { visible: true, latlng: [0, 0] },
        global: {
          mocks: {
            $api: { get },
            $config: { ...config.global.mocks.$config, getLanguageLocale: () => "en" },
            $view: { enter: vi.fn(), leave: vi.fn() },
          },
          stubs: {
            VDialog: { template: "<div><slot /></div>" },
            PMap: { template: '<div class="p-map"></div>', methods: { removeMarker() {}, flyTo() {} } },
          },
        },
      });

      const field = dialog.find(".v-autocomplete input");
      field.element.focus();
      await field.setValue("Berlin");
      await vi.advanceTimersByTimeAsync(300);
      await flushPromises();

      expect(get).toHaveBeenCalledWith("places/search", { params: expect.objectContaining({ q: "Berlin" }) });
      expect(dialog.vm.searchResults.map((r) => r.name)).toEqual(results.map((r) => r.name));
      expect([dialog.vm.currentLat, dialog.vm.currentLng]).toEqual([0, 0]);

      await field.trigger("keydown", { key: "Enter" });
      await vi.runOnlyPendingTimersAsync();
      await flushPromises();

      expect([dialog.vm.currentLat, dialog.vm.currentLng]).toEqual([52.52, 13.405]);
      expect(get).toHaveBeenLastCalledWith("places/reverse?lat=52.52&lng=13.405");
      expect(dialog.vm.location.place.label).toBe("Berlin");
    });
  });

  describe("confirm with pending typed coordinates", () => {
    let dialog;
    let pending;

    // inputStub stands in for PMetaLocationInput: applyPending applies the test's pending position through the
    // same events as the real input.
    const inputStub = {
      template: '<div class="p-meta-location-input"></div>',
      props: ["latlng"],
      emits: ["update:latlng", "changed", "cleared"],
      methods: {
        applyPending() {
          if (!pending) {
            return false;
          }

          this.$emit("update:latlng", pending);
          this.$emit("changed", { lat: pending[0], lng: pending[1] });
          return true;
        },
      },
    };

    const mountDialog = (latlng) => {
      pending = null;
      dialog = mount(PMetaLocationDialog, {
        props: { visible: true, latlng },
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
          stubs: {
            VDialog: { template: "<div><slot /></div>" },
            PMap: { template: '<div class="p-map"></div>', methods: { removeMarker() {}, flyTo() {} } },
            PMetaLocationInput: inputStub,
          },
        },
      });
    };

    afterEach(() => {
      dialog?.unmount();
    });

    it("applies and shows pending coordinates on the first Confirm and confirms them on the second", async () => {
      mountDialog([52.52, 13.405]);
      pending = [48.8566, 2.3522];

      dialog.vm.confirm();

      expect(dialog.emitted("confirm")).toBeFalsy();
      expect(dialog.vm.currentLat).toBe(48.8566);
      expect(dialog.vm.currentLng).toBe(2.3522);
      expect(dialog.vm.locationLoading).toBe(true);
      expect(dialog.vm.$api.get).toHaveBeenLastCalledWith("places/reverse?lat=48.8566&lng=2.3522");

      requests.at(-1).resolve(place("Paris"));
      await flushPromises();
      pending = null;

      dialog.vm.confirm();

      expect(dialog.emitted("confirm")).toEqual([[{ lat: 48.8566, lng: 2.3522, location: { place: { label: "Paris" } } }]]);
    });

    it("reserves the message line below the coordinate field, so the buttons do not move when it shows", () => {
      mountDialog([52.52, 13.405]);

      expect(dialog.findComponent(inputStub).attributes("hide-details")).toBe("false");
    });

    it("confirms in one click without pending coordinates", () => {
      mountDialog([52.52, 13.405]);

      dialog.vm.confirm();

      expect(dialog.emitted("confirm")).toEqual([[{ lat: 52.52, lng: 13.405, location: null }]]);
    });

    it("keeps the dialog open and shows Invalid when Confirm finds text that does not parse", async () => {
      dialog = mount(PMetaLocationDialog, {
        props: { visible: true, latlng: [52.52, 13.405] },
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
          stubs: {
            VDialog: { template: "<div><slot /></div>" },
            PMap: { template: '<div class="p-map"></div>', methods: { removeMarker() {}, flyTo() {} } },
          },
        },
      });

      const field = dialog.find(".input-coordinates input");
      await field.setValue("48°51");

      dialog.vm.confirm();
      await flushPromises();

      expect(dialog.emitted("confirm")).toBeFalsy();
      expect(dialog.emitted("update:latlng")).toBeFalsy();
      expect(field.element.value).toBe("48°51");
      expect(dialog.find(".input-coordinates .v-messages").text()).toBe("Invalid");

      // Once the text parses, Confirm applies it first and confirms it on the next click.
      await field.setValue("48.8566, 2.3522");
      await flushPromises();
      // A message that is leaving stays in the DOM until its transition ends.
      const shown = dialog.findAll(".input-coordinates .v-messages__message").filter((m) => !m.classes("slide-y-transition-leave-active"));
      expect(shown).toHaveLength(0);
      dialog.vm.confirm();
      await flushPromises();
      expect(dialog.emitted("confirm")).toBeFalsy();
      expect([dialog.vm.currentLat, dialog.vm.currentLng]).toEqual([48.8566, 2.3522]);

      requests.at(-1).resolve(place("Paris"));
      await flushPromises();
      dialog.vm.confirm();
      expect(dialog.emitted("confirm")).toEqual([[{ lat: 48.8566, lng: 2.3522, location: { place: { label: "Paris" } } }]]);
    });

    it("confirms in one click when the real input is empty", async () => {
      dialog = mount(PMetaLocationDialog, {
        props: { visible: true, latlng: [52.52, 13.405] },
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
          stubs: {
            VDialog: { template: "<div><slot /></div>" },
            PMap: { template: '<div class="p-map"></div>', methods: { removeMarker() {}, flyTo() {} } },
          },
        },
      });

      // Typing and deleting the text leaves the field empty.
      const field = dialog.find(".input-coordinates input");
      await field.setValue("4");
      await field.setValue("");
      expect(dialog.vm.$refs.input.coordinateInput).toBe("");
      dialog.vm.confirm();

      expect(dialog.emitted("confirm")).toEqual([[{ lat: 52.52, lng: 13.405, location: null }]]);
    });

    it("applies coordinates typed into the real input on the first Confirm of a dialog without a position", async () => {
      dialog = mount(PMetaLocationDialog, {
        props: { visible: true, latlng: [0, 0] },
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
          stubs: {
            VDialog: { template: "<div><slot /></div>" },
            PMap: { template: '<div class="p-map"></div>', methods: { removeMarker() {}, flyTo() {} } },
          },
        },
      });

      const field = dialog.find(".input-coordinates input");
      await field.setValue("48.8566, 2.3522");

      dialog.vm.confirm();
      await flushPromises();

      expect(dialog.emitted("confirm")).toBeFalsy();
      expect(dialog.vm.currentLat).toBe(48.8566);
      expect(dialog.vm.$api.get).toHaveBeenLastCalledWith("places/reverse?lat=48.8566&lng=2.3522");

      requests.at(-1).resolve(place("Paris"));
      await flushPromises();

      dialog.vm.confirm();

      expect(dialog.emitted("confirm")).toEqual([[{ lat: 48.8566, lng: 2.3522, location: { place: { label: "Paris" } } }]]);
    });

    it("does not apply unselected search text on Confirm", async () => {
      mountDialog([52.52, 13.405]);
      dialog.vm.onSearchQueryChange("Berlin");

      dialog.vm.confirm();

      expect(dialog.emitted("confirm")).toEqual([[{ lat: 52.52, lng: 13.405, location: null }]]);
      dialog.vm.clearSearchTimeout();
    });
  });
});
