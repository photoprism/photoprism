import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { mount } from "@vue/test-utils";
import { nextTick } from "vue";
import PMetaLocationInput from "component/meta/location/input.vue";

describe("PMetaLocationInput", () => {
  let wrapper;

  const defaultProps = {
    latlng: [null, null],
    disabled: false,
    label: "Location",
    placeholder: "37.75267, -122.543",
    density: "comfortable",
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

    it("shows Invalid below the field once it loses focus, not while typing", async () => {
      const input = wrapper.find("input");
      // A message that is leaving stays in the DOM until its transition ends.
      const message = () =>
        wrapper
          .findAll(".v-messages__message")
          .filter((m) => !m.classes("slide-y-transition-leave-active"))
          .map((m) => m.text())
          .join();

      await input.trigger("focus");
      await input.setValue("48.8566");
      await nextTick();
      expect(message()).toBe("");

      await input.trigger("blur");
      await nextTick();
      await nextTick();
      expect(message()).toBe("Invalid");

      // While the text stays invalid, every input validates again, so the message disappears as soon as it is valid.
      await input.trigger("focus");
      await input.setValue("48.8566, 2.3522");
      await nextTick();
      await nextTick();
      expect(message()).toBe("");
    });

    it("shows Invalid at once when Enter is pressed on text that does not parse", async () => {
      const input = wrapper.find("input");
      const message = () => wrapper.find(".v-messages").text();

      await input.trigger("focus");
      await input.setValue("48.8566 S, 2.3522 N");
      await nextTick();
      expect(message()).toBe("");

      await input.trigger("keydown.enter");
      await nextTick();
      await nextTick();

      expect(message()).toBe("Invalid");
      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });

    it("shows no message for an empty field", async () => {
      const input = wrapper.find("input");

      await input.trigger("focus");
      await input.setValue("");
      await input.trigger("blur");
      await nextTick();
      await nextTick();

      expect(wrapper.find(".v-messages").text()).toBe("");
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

    it("should auto apply only a complete pair after the debounce delay", async () => {
      for (const [text, expected] of [
        ["33.8688, 151.2093", [33.8688, 151.2093]],
        ["33.8688 S 151.2093 E", [-33.8688, 151.2093]],
        ["S33.8688E151.2093", [-33.8688, 151.2093]],
        ["33.8688 S, 151.2093", [-33.8688, 151.2093]],
        ["N48.8566 E2", [48.8566, 2]],
        ["48°51'24\"N 2°21'0\"E", [48.856667, 2.35]],
      ]) {
        wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });
        await wrapper.find("input").setValue(text);

        vi.advanceTimersByTime(1000);
        await nextTick();

        const emitted = wrapper.emitted("update:latlng");
        expect(emitted, text).toHaveLength(1);
        expect(emitted[0][0][0], text).toBeCloseTo(expected[0], 6);
        expect(emitted[0][0][1], text).toBeCloseTo(expected[1], 6);
        wrapper.unmount();
        wrapper = null;
      }
    });

    it("should not auto apply a pair without a comma or a letter on each value", async () => {
      for (const text of ["48 51", "48°51", "48°51'24\"N 2", "33.8688 151.2093", "33.8688 S 151.2093"]) {
        wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });
        await wrapper.find("input").setValue(text);

        vi.advanceTimersByTime(2000);
        await nextTick();

        expect(wrapper.emitted("update:latlng"), text).toBeFalsy();
        wrapper.unmount();
        wrapper = null;
      }
    });

    it("should apply a pair without a comma on Enter", async () => {
      wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });

      const input = wrapper.find("input");
      await input.setValue("33.8688 151.2093");
      await input.trigger("keydown.enter");

      expect(wrapper.emitted("update:latlng")).toEqual([[[33.8688, 151.2093]]]);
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
  });

  describe("Parse Position", () => {
    it("should parse decimal positions with any mix of commas and whitespace", () => {
      wrapper = createWrapper();

      for (const text of [
        "33.8688, 151.2093",
        "33.8688  , 151.2093",
        "33.8688 151.2093",
        "33.8688,151.2093",
        " 33.8688 ,, 151.2093 ",
        "+33.8688, +151.2093",
      ]) {
        expect(wrapper.vm.parsePosition(text)).toEqual([33.8688, 151.2093]);
      }

      expect(wrapper.vm.parsePosition("-33.8688, -151.2093")).toEqual([-33.8688, -151.2093]);
      expect(wrapper.vm.parsePosition("1e-7, 13.4")).toEqual([1e-7, 13.4]);
    });

    it("should parse degree signs and hemisphere letters before or after the number", () => {
      wrapper = createWrapper();
      const sydney = [-33.8688, 151.2093];

      for (const text of [
        "33.8688 S, 151.2093 E",
        "33.8688S 151.2093E",
        "33.8688S151.2093E",
        "S 33.8688, E 151.2093",
        "s33.8688 e151.2093",
        "33.8688° S, 151.2093° E",
        "33.8688°S, 151.2093°E",
        "-33.8688°, 151.2093°",
        "33.8688 S 151.2093",
        "33.8688 s, 151.2093",
        "S33.8688E151.2093",
        "s 33.8688e151.2093",
      ]) {
        expect(wrapper.vm.parsePosition(text)).toEqual(sydney);
      }

      expect(wrapper.vm.parsePosition("40.7128 N, 74.006 W")).toEqual([40.7128, -74.006]);
      expect(wrapper.vm.parsePosition("N 40.7128 W 74.006")).toEqual([40.7128, -74.006]);
      expect(wrapper.vm.parsePosition("N48.8566E2.3522")).toEqual([48.8566, 2.3522]);
      expect(wrapper.vm.parsePosition("10E20")).toEqual([10, 20]);
      expect(wrapper.vm.parsePosition("1e-7E2")).toEqual([1e-7, 2]);
      // E can only belong to the second value, so it is read as "33.8, E 151.2".
      expect(wrapper.vm.parsePosition("33.8 E 151.2")).toEqual([33.8, 151.2]);
    });

    it("should parse degrees, minutes and seconds with a hemisphere letter", () => {
      wrapper = createWrapper();

      const paris = wrapper.vm.parsePosition("48 deg 51' 24\" N, 2 deg 21' 8\" E");
      expect(paris[0]).toBeCloseTo(48.856667, 6);
      expect(paris[1]).toBeCloseTo(2.352222, 6);

      for (const text of [
        "48°51'24\"N 2°21'8\"E",
        "48°51′24″N, 2°21′8″E",
        "N 48° 51' 24\", E 2° 21' 8\"",
        "48 51 24 N 2 21 8 E",
        "48 deg 51' 24.00\" N, 2 deg 21' 8.00\" E",
      ]) {
        const position = wrapper.vm.parsePosition(text);
        expect(position[0]).toBeCloseTo(48.856667, 6);
        expect(position[1]).toBeCloseTo(2.352222, 6);
      }

      // Degrees, minutes and seconds are rounded to 7 decimals, so the field shows no floating-point noise.
      expect(wrapper.vm.parsePosition("33°52'7.68\"S 151°12'33.48\"E")).toEqual([-33.8688, 151.2093]);
    });

    it("should reject letters with a minus sign, letters on the wrong value, leftover text and out-of-range values", () => {
      wrapper = createWrapper();

      for (const text of [
        "-33.8688 S, 151.2093 E",
        "33.8688 S, -151.2093 E",
        "E 33.8688, N 151.2093",
        "33.8688 E, 151.2093 N",
        "33.8688 S N, 151.2093",
        "48 51 24, 2 21 8",
        "-48 deg 51' 24\" N, 2 deg 21' 8\" E",
        "48.8566, 2.3522 Paris",
        "48.8566, 2.3522,",
        "33.8688151.2093",
        "0x1A, 5",
        "48.8566",
        "",
        "91, 0",
        "90.0000001, 0",
        "0, 181",
        "91 S, 0",
        "0, 180.5 W",
        "1, 2, 3",
        "1e1, 2",
        "10-20",
        "10+20",
      ]) {
        expect(wrapper.vm.parsePosition(text)).toBeNull();
      }

      expect(wrapper.vm.parsePosition("90 S, 180 W")).toEqual([-90, -180]);
    });

    it("should read whole degrees followed by a plain number as one incomplete value", async () => {
      const fragments = ["48°51", "48° 51", "48deg51", "48 deg 51", "48º51", "48°51.4", "-48°51", "N 48°51", "S 33°52", "N48°51.4", "N 48° 2", "48° 59.9"];

      wrapper = createWrapper();
      for (const text of fragments) {
        expect(wrapper.vm.parsePositionParts(text), text).toBeNull();
      }

      // Enter and applyPending, which Save and Confirm call, apply nothing; Enter shows the text as invalid.
      for (const text of fragments) {
        wrapper.unmount();
        wrapper = createWrapper({ autoApply: true, debounceDelay: 1000 });
        const input = wrapper.find("input");
        await input.setValue(text);
        await input.trigger("keydown.enter");
        expect(wrapper.vm.applyPending(), text).toBe(false);
        vi.advanceTimersByTime(2000);
        await nextTick();
        await nextTick();

        expect(wrapper.emitted("update:latlng"), text).toBeFalsy();
        expect(wrapper.find(".v-messages").text(), text).toBe("Invalid");
      }

      // A pasted fragment is not applied either.
      wrapper.unmount();
      wrapper = createWrapper();
      await wrapper.find("input").trigger("paste", { clipboardData: { getData: vi.fn().mockReturnValue("48°51") } });
      expect(wrapper.emitted("update:latlng")).toBeFalsy();
    });

    it("should keep reading two values where the second is signed, 60 or more, or has a degree sign or letter", () => {
      wrapper = createWrapper();

      expect(wrapper.vm.parsePosition("48.8566° 2.3522°")).toEqual([48.8566, 2.3522]);
      expect(wrapper.vm.parsePosition("48.8566°, 2.3522°")).toEqual([48.8566, 2.3522]);
      expect(wrapper.vm.parsePosition("48.8566° 2.3522")).toEqual([48.8566, 2.3522]);
      expect(wrapper.vm.parsePosition("48° 2°")).toEqual([48, 2]);
      expect(wrapper.vm.parsePosition("48°, 2°")).toEqual([48, 2]);
      expect(wrapper.vm.parsePosition("48°, 51")).toEqual([48, 51]);
      expect(wrapper.vm.parsePosition("48° 51 E")).toEqual([48, 51]);
      expect(wrapper.vm.parsePosition("48° N 51")).toEqual([48, 51]);
      expect(wrapper.vm.parsePosition("48°N 51")).toEqual([48, 51]);
      // A signed value or one of 60 or more cannot be minutes, so it is the second value.
      expect(wrapper.vm.parsePosition("-33° 151.2")).toEqual([-33, 151.2]);
      expect(wrapper.vm.parsePosition("37° -122.5")).toEqual([37, -122.5]);
      expect(wrapper.vm.parsePosition("48° -51")).toEqual([48, -51]);
      expect(wrapper.vm.parsePosition("48° +51")).toEqual([48, 51]);
      expect(wrapper.vm.parsePosition("48° 60")).toEqual([48, 60]);
      expect(wrapper.vm.parsePosition("N 48° E 2")).toEqual([48, 2]);
      expect(wrapper.vm.parsePosition("48 51")).toEqual([48, 51]);
      expect(wrapper.vm.parsePosition("48.8566 2.3522")).toEqual([48.8566, 2.3522]);
      expect(wrapper.vm.parsePositionParts("48°51'24\"N 2°21'08\"E").complete).toBe(true);
      expect(wrapper.vm.parsePositionParts("48°51'24\"N 2").complete).toBe(false);
    });

    it("should report whether a parsed position is a complete pair", () => {
      wrapper = createWrapper();

      expect(wrapper.vm.parsePositionParts("33.8688, 151.2093")).toEqual({ position: [33.8688, 151.2093], complete: true });
      expect(wrapper.vm.parsePositionParts("33.8688 S 151.2093 E").complete).toBe(true);
      expect(wrapper.vm.parsePositionParts("33.8688 151.2093").complete).toBe(false);
      expect(wrapper.vm.parsePositionParts("48°51'24\"N 2").complete).toBe(false);
      expect(wrapper.vm.parsePositionParts("48.8566")).toBeNull();
    });

    it("should apply hemisphere letters on Enter and on paste", async () => {
      wrapper = createWrapper();

      const input = wrapper.find("input");
      await input.setValue("33.8688 S, 151.2093 E");
      await input.trigger("keydown.enter");

      expect(wrapper.emitted("update:latlng")).toEqual([[[-33.8688, 151.2093]]]);

      await input.trigger("paste", { clipboardData: { getData: vi.fn().mockReturnValue("40.7128 N, 74.006 W") } });

      expect(wrapper.emitted("update:latlng")[1]).toEqual([[40.7128, -74.006]]);
    });

    it("should leave a paste with leftover text to the field", async () => {
      wrapper = createWrapper();

      const input = wrapper.find("input");
      await input.trigger("paste", { clipboardData: { getData: vi.fn().mockReturnValue("48.8566, 2.3522 Paris") } });

      expect(wrapper.emitted("update:latlng")).toBeFalsy();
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

    it("should apply a pair without a comma or letters", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      await wrapper.find("input").setValue("33.8688 151.2093");

      expect(wrapper.vm.applyPending()).toBe(true);
      expect(wrapper.emitted("update:latlng")).toEqual([[[33.8688, 151.2093]]]);
    });

    it("should apply the parsed position of text with hemisphere letters", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");
      await input.setValue("33.8688 S, 151.2093 E");

      expect(wrapper.vm.applyPending()).toBe(true);
      expect(wrapper.emitted("update:latlng")).toEqual([[[-33.8688, 151.2093]]]);
    });

    it("should not apply text that is not a position", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");

      for (const text of ["48 51 24, 2 21 8", "0x1A, 5", "48.8566, 2.3522 Paris"]) {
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

    it("should not report invalid or unchanged input as pending", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405], autoApply: false });

      const input = wrapper.find("input");

      for (const text of ["48.8566", "48.8566, 2.3522 Paris", "52.5200, 13.4050", "52.52 N, 13.405 E", ""]) {
        await input.setValue(text);
        expect(wrapper.vm.hasPendingInput).toBe(false);
      }

      // The same digits in the other hemisphere differ from the current position.
      await input.setValue("52.52 S, 13.405 E");
      expect(wrapper.vm.hasPendingInput).toBe(true);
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
    it("should discard typed text when mixed values are deleted or restored", async () => {
      wrapper = createWrapper({ latlng: [0, 0], isMixed: true, autoApply: true, debounceDelay: 1000 });

      const input = wrapper.find("input");
      await input.setValue("48.8566, 2.3522");

      await wrapper.setProps({ isDeleted: true, isMixed: false });
      expect(input.element.value).toBe("");
      expect(wrapper.vm.applyPending()).toBe(false);

      vi.advanceTimersByTime(2000);
      await nextTick();

      expect(wrapper.emitted("update:latlng")).toBeFalsy();

      await input.setValue("48.8566 2.3522");
      await wrapper.setProps({ isDeleted: false, isMixed: true });
      expect(input.element.value).toBe("");
    });

    it("should report whether the typed text reads as a position", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      await wrapper.find("input").setValue("40.7128 N, 74.006 W");

      expect(wrapper.vm.showsPosition([40.7128, -74.006])).toBe(true);
      expect(wrapper.vm.showsPosition(["40.7128", "-74.006"])).toBe(true);
      expect(wrapper.vm.showsPosition([40.7128, 74.006])).toBe(false);
      expect(wrapper.vm.showsPosition(undefined)).toBe(false);

      // A pair without a comma or a letter on each value is not kept, so its reading is shown.
      await wrapper.find("input").setValue("40.7128 74.006");
      expect(wrapper.vm.showsPosition([40.7128, 74.006])).toBe(false);

      await wrapper.find("input").setValue("0, 0");

      expect(wrapper.vm.showsPosition([0, 0])).toBe(false);
      expect(wrapper.vm.showsPosition([null, null])).toBe(false);
    });

    it("should keep typed text that reads as the position the host passes back", async () => {
      wrapper = createWrapper({ latlng: [48.8566, 2.3522] });

      const input = wrapper.find("input");
      await input.setValue("40.7128 N, 2.3522");

      // The host writes back the applied position, e.g. after the typing timer or Enter.
      await wrapper.setProps({ latlng: [40.7128, 2.3522] });
      expect(input.element.value).toBe("40.7128 N, 2.3522");

      // A different position from the host still replaces the text.
      await wrapper.setProps({ latlng: [52.52, 13.405] });
      expect(input.element.value).toBe("52.52, 13.405");
    });

    it("should keep applied text when batch edit flips its deleted or mixed state", async () => {
      wrapper = createWrapper({ latlng: [48.8566, 2.3522], isMixed: true });

      const input = wrapper.find("input");
      await input.setValue("40.7128 N, 2.3522");

      await wrapper.setProps({ latlng: [40.7128, 2.3522], isMixed: false, isDeleted: true });
      expect(input.element.value).toBe("40.7128 N, 2.3522");
    });

    it("should show how a pair without a comma or a letter on each value was read once applied", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");
      await input.setValue("2.35 W 48.85");
      await input.trigger("keydown.enter");

      expect(wrapper.emitted("update:latlng")).toEqual([[[2.35, -48.85]]]);

      await wrapper.setProps({ latlng: [2.35, -48.85] });
      expect(input.element.value).toBe("2.35, -48.85");
    });

    it("should show no text once the position becomes 0, 0", async () => {
      wrapper = createWrapper({ latlng: [48.8566, 2.3522] });

      const input = wrapper.find("input");
      await input.setValue("0, 0");
      await wrapper.setProps({ latlng: [0, 0] });

      expect(input.element.value).toBe("");
    });

    it("should keep typed text when the host passes the same position again", async () => {
      wrapper = createWrapper({ latlng: [52.52, 13.405] });

      const input = wrapper.find("input");
      await input.setValue("48.8566 2.3522");

      // A host re-render passes a new array with the same values.
      await wrapper.setProps({ latlng: [52.52, 13.405] });
      expect(input.element.value).toBe("48.8566 2.3522");

      await wrapper.setProps({ latlng: [40.7128, -74.006] });
      expect(input.element.value).toBe("40.7128, -74.006");
    });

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
