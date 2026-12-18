import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
import PMetaLocationInput from "component/meta/location/input.vue";

describe("PMetaLocationInput", () => {
  let wrapper;

  const defaultProps = {
    latlng: [null, null],
    disabled: false,
    hideDetails: true,
    label: "Location",
    placeholder: "37.75267, -122.543",
    density: "comfortable",
    validateOn: "input",
    showMapButton: false,
    icon: "mdi-map-marker",
    mapButtonTitle: "Open Map",
    mapButtonDisabled: false,
    enableUndo: false,
    autoApply: true,
    debounceDelay: 1000,
  };

  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
    }
    vi.useRealTimers();
    vi.clearAllTimers();
  });

  const createWrapper = (props = {}) => {
    return mount(PMetaLocationInput, {
      props: { ...defaultProps, ...props },
    });
  };

  describe("Component Rendering", () => {
    it("should render input field with correct placeholder", () => {
      const placeholder = "Custom placeholder";
      wrapper = createWrapper({ placeholder });

      const input = wrapper.find("input");
      expect(input.exists()).toBe(true);
      expect(input.attributes("placeholder")).toBe(placeholder);
    });

    it("should disable input when disabled prop is true", () => {
      wrapper = createWrapper({ disabled: true });

      const input = wrapper.find("input");
      expect(input.attributes("disabled")).toBeDefined();
    });

    it("should show map button when showMapButton is true", () => {
      wrapper = createWrapper({ showMapButton: true });

      const mapButton = wrapper.find(".action-map");
      expect(mapButton.exists()).toBe(true);
    });

    it("should display existing coordinates in input field", async () => {
      wrapper = createWrapper({ latlng: [37.7749, -122.4194] });

      await nextTick();
      const input = wrapper.find("input");
      expect(input.element.value).toBe("37.7749, -122.4194");
    });
  });

  describe("User Input and Validation", () => {
    beforeEach(() => {
      wrapper = createWrapper();
    });

    it("should emit coordinates when valid input is entered and Enter is pressed", async () => {
      const input = wrapper.find("input");

      await input.setValue("37.7749, -122.4194");
      await input.trigger("keydown.enter");

      expect(wrapper.emitted("update:latlng")).toEqual([[[37.7749, -122.4194]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 37.7749, lng: -122.4194 }]]);
    });

    it("should not emit coordinates for invalid input", async () => {
      const input = wrapper.find("input");

      await input.setValue("invalid coordinates");
      await input.trigger("keydown.enter");

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
      expect(wrapper.emitted("changed")).toBeFalsy();
    });

    it("should handle various valid coordinate formats", async () => {
      const input = wrapper.find("input");

      // Test with spaces around comma
      await input.setValue("90, 180");
      await input.trigger("keydown.enter");

      expect(wrapper.emitted("update:latlng")[0]).toEqual([[90, 180]]);
    });
  });

  describe("Button Interactions", () => {
    it("should emit open-map event when map button is clicked", async () => {
      wrapper = createWrapper({ showMapButton: true });

      const mapButton = wrapper.find(".action-map");
      await mapButton.trigger("click");

      expect(wrapper.emitted("open-map")).toBeTruthy();
    });

    it("should clear coordinates when clear button is clicked", async () => {
      wrapper = createWrapper({ latlng: [37.7749, -122.4194] });

      // Wait for component to initialize and coordinateInput to be set
      await nextTick();

      const clearButton = wrapper.find(".action-delete");
      expect(clearButton.exists()).toBe(true);

      await clearButton.trigger("click");

      expect(wrapper.emitted("update:latlng")).toEqual([[[0, 0]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 0, lng: 0 }]]);
      expect(wrapper.emitted("cleared")).toBeTruthy();
    });

    it("should show and work with undo button when enabled", async () => {
      wrapper = createWrapper({ enableUndo: true, latlng: [37.7749, -122.4194] });

      // Wait for component to initialize and coordinateInput to be set
      await nextTick();

      // Clear coordinates first
      const clearButton = wrapper.find(".action-delete");
      expect(clearButton.exists()).toBe(true);
      await clearButton.trigger("click");
      await nextTick();

      // Undo button should appear
      const undoButton = wrapper.find(".action-undo");
      expect(undoButton.exists()).toBe(true);

      // Click undo to restore coordinates
      await undoButton.trigger("click");

      const latlngEmits = wrapper.emitted("update:latlng");

      // Last emit should restore original coordinates
      expect(latlngEmits[latlngEmits.length - 1]).toEqual([[37.7749, -122.4194]]);
    });
  });

  describe("Auto Apply Feature", () => {
    it("should auto apply valid coordinates after debounce delay", async () => {
      wrapper = createWrapper({ autoApply: true, debounceDelay: 500 });

      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");

      // Should not emit immediately
      expect(wrapper.emitted("update:latlng")).toBeFalsy();

      // Fast forward timer
      vi.advanceTimersByTime(500);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[37.7749, -122.4194]]]);
    });

    it("should apply coordinates once when Enter is pressed before the debounce delay", async () => {
      wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });

      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");
      await input.trigger("keydown.enter");

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[37.7749, -122.4194]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 37.7749, lng: -122.4194 }]]);
    });

    it("should apply new input after Enter once the debounce delay has passed", async () => {
      wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });

      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");
      await input.trigger("keydown.enter");
      await input.setValue("40.7128, -74.006");

      vi.advanceTimersByTime(999);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[37.7749, -122.4194]]]);

      vi.advanceTimersByTime(1001);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[37.7749, -122.4194]], [[40.7128, -74.006]]]);
      expect(wrapper.emitted("changed")).toHaveLength(2);
    });

    it("should not apply invalid input when Enter is pressed or later", async () => {
      wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });

      const input = wrapper.find("input");
      await input.setValue("37.7749");
      await input.trigger("keydown.enter");

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
      expect(wrapper.emitted("changed")).toBeFalsy();
    });

    it("should not apply pending input once the typing timer is canceled", async () => {
      wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });

      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");

      wrapper.vm.cancelInputTimeout();
      expect(wrapper.vm.inputTimeout).toBeNull();

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });

    it("should not auto apply when autoApply is disabled", async () => {
      wrapper = createWrapper({ autoApply: false });

      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");

      vi.advanceTimersByTime(1000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });
  });

  describe("Parsed Coordinate Input", () => {
    it("should return the typed position, or null for input that is not a position", async () => {
      wrapper = createWrapper();

      const input = wrapper.find("input");
      await input.setValue(" 48.8566 , 2.3522 ");
      expect(wrapper.vm.parsedCoordinateInput).toEqual([48.8566, 2.3522]);
      expect(wrapper.vm.isValidCoordinateInput).toBe(true);

      await input.setValue("91, 0");
      expect(wrapper.vm.parsedCoordinateInput).toBeNull();
      expect(wrapper.vm.isValidCoordinateInput).toBe(false);

      await input.setValue("48.8566");
      expect(wrapper.vm.parsedCoordinateInput).toBeNull();

      await input.setValue("");
      expect(wrapper.vm.parsedCoordinateInput).toBeNull();
    });

    it("should report whether the input consists of two plain decimal numbers", async () => {
      wrapper = createWrapper();

      const input = wrapper.find("input");

      for (const text of ["48.8566, 2.3522", " -33.8688 ,151.2093 ", "+1., .5", "0, 0"]) {
        await input.setValue(text);
        expect(wrapper.vm.isPlainCoordinateInput).toBe(true);
      }

      for (const text of ["33.8688 S, 151.2093 E", "1e1, 2", "48.8566", "", "1, 2, 3"]) {
        await input.setValue(text);
        expect(wrapper.vm.isPlainCoordinateInput).toBe(false);
      }
    });
  });

  describe("Apply Pending Input", () => {
    it("should apply valid typed coordinates that differ from the current position", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");
      await input.setValue("48.8566, 2.3522");

      expect(wrapper.vm.applyPending()).toBe(true);
      expect(wrapper.emitted("update:latlng")).toEqual([[[48.8566, 2.3522]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 48.8566, lng: 2.3522 }]]);

      // The typing timer is canceled, so the coordinates are not applied again.
      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toHaveLength(1);
    });

    it("should apply typed coordinates when there is no current position", async () => {
      wrapper = createWrapper({ latlng: [null, null] });

      const input = wrapper.find("input");
      await input.setValue("48.8566, 2.3522");

      expect(wrapper.vm.applyPending()).toBe(true);

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[48.8566, 2.3522]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 48.8566, lng: 2.3522 }]]);
    });

    it("should not apply 0, 0 when there is no current position", async () => {
      wrapper = createWrapper({ latlng: [null, null] });

      const input = wrapper.find("input");
      await input.setValue("0, 0");

      expect(wrapper.vm.applyPending()).toBe(false);
      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });

    it("should apply typed coordinates over mixed values in batch edit", async () => {
      wrapper = createWrapper({ latlng: [0, 0], isMixed: true });

      expect(wrapper.vm.applyPending()).toBe(false);

      const input = wrapper.find("input");
      await input.setValue("48.8566, 2.3522");

      expect(wrapper.vm.applyPending()).toBe(true);
      expect(wrapper.emitted("update:latlng")).toEqual([[[48.8566, 2.3522]]]);
    });

    it("should not apply coordinates that equal the current position", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");
      await input.setValue("52.5200, 13.4050");

      expect(wrapper.vm.applyPending()).toBe(false);

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });

    it("should not apply invalid or empty input", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");
      await input.setValue("48.8566");

      expect(wrapper.vm.applyPending()).toBe(false);

      await input.setValue("");

      expect(wrapper.vm.applyPending()).toBe(false);

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
      expect(wrapper.emitted("changed")).toBeFalsy();
    });

    it("should not apply text that only starts with numbers", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");

      for (const text of ["33.8688 S, 151.2093 E", "48°51'24\"N, 2°21'08\"E", "48 51 24, 2 21 8", "0x1A, 5"]) {
        await input.setValue(text);
        expect(wrapper.vm.applyPending()).toBe(false);
      }

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });

    it("should not apply anything when the field shows the current position", () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      expect(wrapper.vm.applyPending()).toBe(false);
      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });
  });

  describe("Pending Input", () => {
    it("should report pending input while typed coordinates differ from the current position", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405], autoApply: false });

      expect(wrapper.vm.hasPendingInput).toBe(false);

      const input = wrapper.find("input");
      await input.setValue("48.8566, 2.3522");

      expect(wrapper.vm.hasPendingInput).toBe(true);

      // The host applies the typed position, which ends the pending state.
      await wrapper.setProps({ latlng: [48.8566, 2.3522] });

      expect(wrapper.vm.hasPendingInput).toBe(false);
    });

    it("should not report invalid, loose or unchanged input as pending", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405], autoApply: false });

      const input = wrapper.find("input");

      for (const text of ["48.8566", "33.8688 S, 151.2093 E", "52.5200, 13.4050", ""]) {
        await input.setValue(text);
        expect(wrapper.vm.hasPendingInput).toBe(false);
      }
    });
  });

  describe("Paste Functionality", () => {
    beforeEach(() => {
      wrapper = createWrapper();
    });

    it("should handle paste with valid coordinates", async () => {
      const input = wrapper.find("input");

      const pasteEvent = new Event("paste");
      pasteEvent.clipboardData = {
        getData: vi.fn().mockReturnValue("40.7128, -74.0060"),
      };

      await input.trigger("paste", { clipboardData: pasteEvent.clipboardData });

      expect(wrapper.emitted("update:latlng")).toEqual([[[40.7128, -74.006]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 40.7128, lng: -74.006 }]]);
    });

    it("should apply pasted coordinates once when the typing timer is pending", async () => {
      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");

      await input.trigger("paste", { clipboardData: { getData: vi.fn().mockReturnValue("40.7128, -74.0060") } });
      // Hosts write the applied position back, which also replaces the typed text.
      await wrapper.setProps({ latlng: [40.7128, -74.006] });

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[40.7128, -74.006]]]);
      expect(wrapper.emitted("changed")).toEqual([[{ lat: 40.7128, lng: -74.006 }]]);
    });

    it("should show the pasted position when it equals the current one", async () => {
      await wrapper.setProps({ latlng: [40.7128, -74.006] });
      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");

      // The host value is unchanged, so no write-back replaces the typed text.
      await input.trigger("paste", { clipboardData: { getData: vi.fn().mockReturnValue("40.7128, -74.0060") } });
      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(input.element.value).toBe("40.7128, -74.006");
      expect(wrapper.emitted("update:latlng")).toEqual([[[40.7128, -74.006]]]);
    });

    it("should keep the typing timer when the pasted text is not a position", async () => {
      const input = wrapper.find("input");
      await input.setValue("37.7749, -122.4194");

      await input.trigger("paste", { clipboardData: { getData: vi.fn().mockReturnValue("not a position") } });

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toEqual([[[37.7749, -122.4194]]]);
    });

    it("should handle paste with space-separated coordinates", async () => {
      const input = wrapper.find("input");

      const pasteEvent = new Event("paste");
      pasteEvent.clipboardData = {
        getData: vi.fn().mockReturnValue("40.7128 -74.0060"),
      };

      await input.trigger("paste", { clipboardData: pasteEvent.clipboardData });

      expect(wrapper.emitted("update:latlng")).toEqual([[[40.7128, -74.006]]]);
    });
  });

  describe("Props Updates", () => {
    it("should update input field when lat/lng props change", async () => {
      wrapper = createWrapper();

      await wrapper.setProps({ latlng: [40.7128, -74.006] });

      const input = wrapper.find("input");
      expect(input.element.value).toBe("40.7128, -74.006");
    });

    it("should clear input field when coordinates are invalid", async () => {
      wrapper = createWrapper({ latlng: [0, 0] });

      await nextTick();
      const input = wrapper.find("input");
      expect(input.element.value).toBe("");
    });
  });
});
