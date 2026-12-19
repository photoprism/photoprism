import { describe, it, expect, vi, beforeEach, afterEach, onTestFinished } from "vitest";
import { shallowMount, flushPromises, config as VTUConfig } from "@vue/test-utils";
import { nextTick, reactive } from "vue";
import PPhotoBatchEdit from "component/photo/batch-edit.vue";
import * as contexts from "options/contexts";
import { Batch } from "model/batch";
import Thumb from "model/thumb";
import { Deleted, Mixed } from "options/options";
import typeaheadCache from "common/typeahead-cache";
import Config from "common/config";

// Mock the models and dependencies
vi.mock("model/batch");
vi.mock("model/album");
vi.mock("model/label");
vi.mock("model/thumb");

// locationPending is the position the PMetaLocationInput stub applies on applyPending, or null if none is pending.
let locationPending = null;
let locationApplyCalls = 0;

// locationInputStub stands in for PMetaLocationInput and applies a pending position through the same events.
const locationInputStub = {
  template: '<div class="p-meta-location-input"></div>',
  props: ["latlng", "label"],
  emits: ["update:latlng", "changed", "open-map", "delete", "undo"],
  methods: {
    applyPending() {
      locationApplyCalls++;

      if (!locationPending) {
        return false;
      }

      this.$emit("update:latlng", locationPending);
      this.$emit("changed", { lat: locationPending[0], lng: locationPending[1] });
      return true;
    },
  },
};

describe("component/photo/batch-edit", () => {
  let wrapper;
  let mockBatchInstance;

  // mountWithConfig mounts PPhotoBatchEdit with the same stubs as the
  // default wrapper but lets callers override the $config feature/allow
  // accessors so the per-section gating computeds can be exercised.
  const mountWithConfig = ({ feature, allow }) => {
    return shallowMount(PPhotoBatchEdit, {
      props: {
        visible: false,
        selection: mockSelection,
        openDate: vi.fn(),
        openLocation: vi.fn(),
        editPhoto: vi.fn(),
      },
      global: {
        mocks: {
          $lightbox: { openView: vi.fn() },
          $vuetify: { display: { mdAndDown: false } },
          $config: {
            feature,
            allow,
            allowAny(resource, perms) {
              return perms.some((perm) => this.allow(resource, perm));
            },
            allowAlbumChanges: Config.prototype.allowAlbumChanges,
            get: () => false,
            getSettings: () => ({ features: {} }),
            deny: () => false,
            featExperimental: () => false,
            featDevelop: () => false,
            values: {},
            dir: () => "ltr",
          },
        },
        stubs: {
          VDialog: {
            template: '<div class="v-dialog">' + '<slot v-if="modelValue" />' + "</div>",
            props: ["modelValue"],
          },
          VDataTable: { template: '<div class="v-data-table"></div>', props: ["headers", "items"] },
          PMetaLocationInput: {
            template: '<div class="p-meta-location-input"></div>',
            props: ["latlng", "label"],
            emits: ["update:latlng", "changed", "open-map", "delete", "undo"],
          },
          PMetaLocationDialog: {
            template: '<div class="p-meta-location-dialog"></div>',
            props: ["visible", "latlng"],
            emits: ["close", "confirm"],
          },
          PInputChipSelector: {
            template: '<div class="p-input-chip-selector"></div>',
            props: ["items", "availableItems"],
            emits: ["update:items"],
          },
          IconLivePhoto: { template: '<i class="icon-live-photo"></i>' },
        },
      },
    });
  };

  const mockSelection = ["uid1", "uid2", "uid3"];

  const mockModels = [
    {
      ID: 1,
      UID: "uid1",
      Title: "Photo 1",
      FileName: "photo1.jpg",
      Type: "image",
      getOriginalName: () => "photo1.jpg",
      thumbnailUrl: (size) => `/thumb/${size}/photo1.jpg`,
    },
    {
      ID: 2,
      UID: "uid2",
      Title: "Photo 2",
      FileName: "photo2.jpg",
      Type: "video",
      getOriginalName: () => "photo2.jpg",
      thumbnailUrl: (size) => `/thumb/${size}/photo2.jpg`,
    },
    {
      ID: 3,
      UID: "uid3",
      Title: "Photo 3",
      FileName: "photo3.jpg",
      Type: "live",
      getOriginalName: () => "photo3.jpg",
      thumbnailUrl: (size) => `/thumb/${size}/photo3.jpg`,
    },
  ];

  const mockValues = {
    Title: { value: "Test Title", mixed: false },
    Caption: { value: "", mixed: true },
    DetailsSubject: { value: "Test Subject", mixed: false },
    Day: { value: 15, mixed: false },
    Month: { value: 6, mixed: false },
    Year: { value: 2023, mixed: false },
    TimeZone: { value: "UTC", mixed: false },
    Country: { value: "US", mixed: false },
    Altitude: { value: 100, mixed: false },
    Lat: { value: 37.7749, mixed: false },
    Lng: { value: -122.4194, mixed: false },
    DetailsArtist: { value: "Test Artist", mixed: false },
    DetailsCopyright: { value: "Test Copyright", mixed: false },
    DetailsLicense: { value: "Test License", mixed: false },
    Type: { value: "image", mixed: false },
    Scan: { value: true, mixed: false },
    Favorite: { value: false, mixed: true },
    Private: { value: false, mixed: false },
    Panorama: { value: false, mixed: false },
    Albums: { items: [], mixed: false, action: "none" },
    Labels: { items: [], mixed: false, action: "none" },
  };

  const mockDefaultFormData = {
    Title: { value: "Test", action: "none", mixed: false },
    DetailsSubject: { value: "", action: "none", mixed: false },
    Caption: { value: "", action: "none", mixed: false },
    Day: { value: 0, action: "none", mixed: false },
    Month: { value: 0, action: "none", mixed: false },
    Year: { value: 0, action: "none", mixed: false },
    TimeZone: { value: "UTC", action: "none", mixed: false },
    Country: { value: "US", action: "none", mixed: false },
    Altitude: { value: 0, action: "none", mixed: false },
    Lat: { value: 37.7749, action: "none", mixed: false },
    Lng: { value: -122.4194, action: "none", mixed: false },
    DetailsArtist: { value: "", action: "none", mixed: false },
    DetailsCopyright: { value: "", action: "none", mixed: false },
    DetailsLicense: { value: "", action: "none", mixed: false },
    DetailsKeywords: { value: "", action: "none", mixed: false },
    Type: { value: "image", action: "none", mixed: false },
    Iso: { value: 0, action: "none", mixed: false },
    FocalLength: { value: 0, action: "none", mixed: false },
    FNumber: { value: 0, action: "none", mixed: false },
    Exposure: { value: "", action: "none", mixed: false },
    CameraID: { value: 0, action: "none", mixed: false },
    LensID: { value: 0, action: "none", mixed: false },
    Scan: { value: false, action: "none", mixed: false },
    Private: { value: false, action: "none", mixed: false },
    Favorite: { value: false, action: "none", mixed: false },
    Panorama: { value: false, action: "none", mixed: false },
    Albums: { items: [], mixed: false, action: "none" },
    Labels: { items: [], mixed: false, action: "none" },
  };

  beforeEach(() => {
    // Reset all mocks
    vi.clearAllMocks();

    // Create a mock instance of Batch with proper method mocking
    mockBatchInstance = {
      models: mockModels,
      values: mockValues,
      selection: [
        { id: "uid1", selected: true },
        { id: "uid2", selected: true },
        { id: "uid3", selected: true },
      ],
      load: vi.fn(),
      save: vi.fn(),
      getDefaultFormData: vi.fn(),
      getLengthOfAllSelected: vi.fn(),
      isSelected: vi.fn(),
      toggle: vi.fn(),
      toggleAll: vi.fn(),
    };

    // Configure mock method behaviors
    mockBatchInstance.load.mockResolvedValue(mockBatchInstance);
    mockBatchInstance.save.mockResolvedValue(mockBatchInstance);
    mockBatchInstance.getDefaultFormData.mockReturnValue(mockDefaultFormData);
    mockBatchInstance.getLengthOfAllSelected.mockReturnValue(3);
    mockBatchInstance.isSelected.mockReturnValue(true);

    // Mock the Batch constructor to return our mock instance. Vitest 4 invokes
    // the mock as a constructor via `new`, so the implementation must be a
    // regular function (an arrow function is not constructable).
    vi.mocked(Batch).mockImplementation(function () {
      return mockBatchInstance;
    });

    wrapper = shallowMount(PPhotoBatchEdit, {
      props: {
        visible: false, // Start with false to avoid initial rendering issues
        selection: mockSelection,
        openDate: vi.fn(),
        openLocation: vi.fn(),
        editPhoto: vi.fn(),
      },
      global: {
        mocks: {
          $lightbox: {
            openView: vi.fn(),
          },
          $vuetify: { display: { mdAndDown: false } },
        },
        stubs: {
          VDialog: {
            template: '<div class="v-dialog">' + '<slot v-if="modelValue" />' + "</div>",
            props: ["modelValue"],
          },
          VDataTable: {
            template: '<div class="v-data-table"></div>',
            props: ["headers", "items"],
          },
          PMetaLocationInput: {
            template: '<div class="p-meta-location-input"></div>',
            props: ["latlng", "label"],
            emits: ["update:latlng", "changed", "open-map", "delete", "undo"],
          },
          PMetaLocationDialog: {
            template: '<div class="p-meta-location-dialog"></div>',
            props: ["visible", "latlng"],
            emits: ["close", "confirm"],
          },
          PInputChipSelector: {
            template: '<div class="p-input-chip-selector"></div>',
            props: ["items", "availableItems"],
            emits: ["update:items"],
          },
          IconLivePhoto: {
            template: '<i class="icon-live-photo"></i>',
          },
        },
      },
    });

    // Initialize component state to simulate visible=true flow
    wrapper.vm.values = { ...mockValues };
    if (typeof wrapper.vm.setFormData === "function") {
      wrapper.vm.setFormData();
    }
    wrapper.vm.allSelectedLength = mockBatchInstance.getLengthOfAllSelected();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    if (wrapper) {
      wrapper.unmount();
    }
  });

  describe("Computed Properties", () => {
    beforeEach(() => {
      // Set up component state for computed property tests
      wrapper.vm.model = mockBatchInstance;
      wrapper.vm.values = mockValues;
      // Merge into existing complete formData to avoid template access errors
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Lat: { value: 37.7749, action: "none", mixed: false },
        Lng: { value: -122.4194, action: "none", mixed: false },
      };
    });

    it("should compute form title correctly", () => {
      expect(wrapper.vm.formTitle).toBe("Edit Photos (3)");
    });

    it("should compute current coordinates correctly", () => {
      const coords = wrapper.vm.currentCoordinates;
      expect(coords).toEqual([37.7749, -122.4194]);
    });

    it("should handle mixed location state", () => {
      wrapper.vm.values = {
        Lat: { mixed: true },
        Lng: { mixed: true },
      };

      expect(wrapper.vm.isLocationMixed).toBe(true);
      expect(wrapper.vm.currentCoordinates).toEqual([0, 0]);
    });

    // availableLabelOptions / availableAlbumOptions are computeds that
    // hide already-selected items from the chip-selector dropdown and
    // sort the survivors via locale-aware compare. Raw cache results
    // live on cachedLabelOptions / cachedAlbumOptions so the canonical
    // resolveLabelFromText path still finds matches for items already
    // in labelItems.
    it("filters cached label options by labelItems and sorts alphabetically", () => {
      wrapper.vm.cachedLabelOptions = [
        { value: "lbl-mountain", title: "Mountain" },
        { value: "lbl-apple", title: "apple" },
        { value: "lbl-beach", title: "Beach" },
        { value: "lbl-earth", title: "Earth" },
      ];
      wrapper.vm.labelItems = [{ value: "lbl-earth", title: "Earth", action: "none" }];

      const titles = wrapper.vm.availableLabelOptions.map((o) => o.title);
      // Earth is filtered (in labelItems); the rest sort case-insensitively.
      expect(titles).toEqual(["apple", "Beach", "Mountain"]);
    });

    it("filters labelItems by normalized title (punctuation/case variants collapse)", () => {
      wrapper.vm.cachedLabelOptions = [
        { value: "lbl-hc-canonical", title: "hello-cat" },
        { value: "lbl-mountain", title: "Mountain" },
      ];
      wrapper.vm.labelItems = [{ value: "lbl-hc", title: "Hello Cat", action: "add" }];

      const titles = wrapper.vm.availableLabelOptions.map((o) => o.title);
      expect(titles).toEqual(["Mountain"]);
    });

    it("filters cached album options by albumItems and sorts alphabetically", () => {
      wrapper.vm.cachedAlbumOptions = [
        { value: "alb-zebra", title: "Zebra" },
        { value: "alb-alpha", title: "alpha" },
        { value: "alb-mango", title: "Mango" },
      ];
      wrapper.vm.albumItems = [{ value: "alb-mango", title: "Mango", action: "add" }];

      const titles = wrapper.vm.availableAlbumOptions.map((o) => o.title);
      expect(titles).toEqual(["alpha", "Zebra"]);
    });

    it("visibleToggleFields lists every toggle while private is enabled", () => {
      const w = mountWithConfig({ feature: () => true, allow: () => true });
      expect(w.vm.visibleToggleFields).toEqual(["Scan", "Favorite", "Private", "Panorama"]);
      w.unmount();
    });

    it("visibleToggleFields omits Private while private is disabled", () => {
      const w = mountWithConfig({ feature: (n) => n !== "private", allow: () => true });
      expect(w.vm.visibleToggleFields).toEqual(["Scan", "Favorite", "Panorama"]);
      w.unmount();
    });

    it("does not send a changed toggle once its feature is disabled", async () => {
      const features = reactive({ favorites: true, private: true });
      const w = mountWithConfig({ feature: (n) => features[n] ?? true, allow: () => true });
      w.vm.formData = {
        Favorite: { value: true, action: "update", mixed: false },
        Private: { value: true, action: "update", mixed: false },
        Scan: { value: true, action: "update", mixed: false },
      };

      expect(Object.keys(w.vm.getFilteredFormData())).toEqual(["Favorite", "Private", "Scan"]);
      features.private = false;
      await nextTick();
      expect(Object.keys(w.vm.getFilteredFormData())).toEqual(["Favorite", "Scan"]);
      features.favorites = false;
      features.private = true;
      await nextTick();
      expect(Object.keys(w.vm.getFilteredFormData())).toEqual(["Private", "Scan"]);
      w.unmount();
    });

    it("visibleToggleFields omits Favorite while favorites are disabled", () => {
      const w = mountWithConfig({ feature: (n) => n !== "favorites", allow: () => true });
      expect(w.vm.visibleToggleFields).toEqual(["Scan", "Private", "Panorama"]);
      w.unmount();
    });

    it("renders the Favorite and Private toggles only while their features are enabled", async () => {
      const renderSlots = VTUConfig.global.renderStubDefaultSlot;
      VTUConfig.global.renderStubDefaultSlot = true;
      onTestFinished(() => {
        VTUConfig.global.renderStubDefaultSlot = renderSlots;
      });
      const enabled = mountWithConfig({ feature: () => true, allow: () => true });
      const disabled = mountWithConfig({ feature: (n) => n !== "private", allow: () => true });
      const noFavorites = mountWithConfig({ feature: (n) => n !== "favorites", allow: () => true });
      for (const w of [enabled, disabled, noFavorites]) {
        w.vm.fetchAvailableOptions = vi.fn().mockResolvedValue();
        await w.setProps({ visible: true });
        w.vm.model = { ...w.vm.model, values: mockValues };
        w.vm.values = { ...mockValues };
        w.vm.setFormData();
        await nextTick();
      }
      const labels = (w) => w.findAll("label.form-label").map((l) => l.text());
      expect(labels(enabled)).toEqual(expect.arrayContaining(["Scan", "Favorite", "Private", "Panorama"]));
      expect(labels(disabled)).toEqual(expect.arrayContaining(["Scan", "Favorite", "Panorama"]));
      expect(labels(disabled)).not.toContain("Private");
      expect(labels(noFavorites)).toEqual(expect.arrayContaining(["Scan", "Private", "Panorama"]));
      expect(labels(noFavorites)).not.toContain("Favorite");
      enabled.unmount();
      disabled.unmount();
      noFavorites.unmount();
    });

    // canViewLabels gates the Labels section on the deployment's feature flag
    // and the session's grant, as lightbox/sidebar.vue does; canChangeAlbums
    // gates the Albums section through $config.allowAlbumChanges().
    it("canViewLabels is true when feature and ACL both admit", () => {
      const w = mountWithConfig({
        feature: (n) => (n === "labels" ? true : true),
        allow: (r, p) => (r === "labels" && p === "search" ? true : true),
      });
      expect(w.vm.canViewLabels).toBe(true);
      w.unmount();
    });

    it("canViewLabels is false when feature labels is disabled", () => {
      const w = mountWithConfig({
        feature: (n) => (n === "labels" ? false : true),
        allow: () => true,
      });
      expect(w.vm.canViewLabels).toBe(false);
      w.unmount();
    });

    it("canViewLabels is false when ACL denies labels:search", () => {
      const w = mountWithConfig({
        feature: () => true,
        allow: (r, p) => !(r === "labels" && p === "search"),
      });
      expect(w.vm.canViewLabels).toBe(false);
      w.unmount();
    });

    it("canChangeAlbums is false when feature albums is disabled", () => {
      const w = mountWithConfig({
        feature: (n) => (n === "albums" ? false : true),
        allow: () => true,
      });
      expect(w.vm.canChangeAlbums).toBe(false);
      w.unmount();
    });

    it("canChangeAlbums is true with albums:create or albums:upload", () => {
      const create = mountWithConfig({ feature: () => true, allow: (r, p) => !(r === "albums" && p === "upload") });
      expect(create.vm.canChangeAlbums).toBe(true);
      create.unmount();
      const upload = mountWithConfig({ feature: () => true, allow: (r, p) => !(r === "albums" && p === "create") });
      expect(upload.vm.canChangeAlbums).toBe(true);
      upload.unmount();
    });

    it("canChangeAlbums is false without albums:create and albums:upload", () => {
      const w = mountWithConfig({
        feature: () => true,
        allow: (r, p) => !(r === "albums" && (p === "create" || p === "upload")),
      });
      expect(w.vm.canChangeAlbums).toBe(false);
      w.unmount();
    });

    it("canChangeAlbums is false when ACL denies albums:search", () => {
      const w = mountWithConfig({ feature: () => true, allow: (r, p) => !(r === "albums" && p === "search") });
      expect(w.vm.canChangeAlbums).toBe(false);
      w.unmount();
    });

    it("renders the Albums section only when canChangeAlbums is true", async () => {
      const renderSlots = VTUConfig.global.renderStubDefaultSlot;
      VTUConfig.global.renderStubDefaultSlot = true;
      onTestFinished(() => {
        VTUConfig.global.renderStubDefaultSlot = renderSlots;
      });
      const denied = mountWithConfig({
        feature: () => true,
        allow: (r, p) => !(r === "albums" && (p === "create" || p === "upload")),
      });
      const allowed = mountWithConfig({ feature: () => true, allow: () => true });
      for (const w of [denied, allowed]) {
        w.vm.fetchAvailableOptions = vi.fn().mockResolvedValue();
        await w.setProps({ visible: true });
        w.vm.model = { ...w.vm.model, values: mockValues };
        w.vm.values = { ...mockValues };
        w.vm.setFormData();
        await nextTick();
      }
      expect(allowed.find(".input-labels").exists()).toBe(true);
      expect(allowed.find(".input-albums").exists()).toBe(true);
      expect(denied.find(".input-labels").exists()).toBe(true);
      expect(denied.find(".input-albums").exists()).toBe(false);
      denied.unmount();
      allowed.unmount();
    });

    it("fetchAvailableOptions fetches albums only with albums:create or albums:upload", async () => {
      const getAlbums = vi.spyOn(typeaheadCache, "getAlbums").mockResolvedValue([{ UID: "alb-1", Title: "One" }]);
      const getLabels = vi.spyOn(typeaheadCache, "getLabels").mockResolvedValue([]);
      onTestFinished(() => {
        getAlbums.mockRestore();
        getLabels.mockRestore();
      });

      const denied = mountWithConfig({
        feature: () => true,
        allow: (r, p) => !(r === "albums" && (p === "create" || p === "upload")),
      });
      denied.vm.cachedAlbumOptions = [{ value: "alb-stale", title: "Stale" }];
      await denied.vm.fetchAvailableOptions();
      expect(getAlbums).not.toHaveBeenCalled();
      expect(getLabels).toHaveBeenCalled();
      expect(denied.vm.cachedAlbumOptions).toEqual([]);
      denied.unmount();

      const allowed = mountWithConfig({ feature: () => true, allow: () => true });
      await allowed.vm.fetchAvailableOptions();
      expect(getAlbums).toHaveBeenCalled();
      expect(allowed.vm.cachedAlbumOptions).toEqual([{ value: "alb-1", title: "One" }]);
      allowed.unmount();
    });

    it("fetchAvailableOptions skips both cache fetches when sections are gated off", async () => {
      const w = mountWithConfig({
        feature: (n) => (n === "labels" || n === "albums" ? false : true),
        allow: () => true,
      });
      w.vm.cachedAlbumOptions = [{ value: "alb-stale", title: "Stale" }];
      w.vm.cachedLabelOptions = [{ value: "lbl-stale", title: "Stale" }];

      await w.vm.fetchAvailableOptions();

      expect(w.vm.cachedAlbumOptions).toEqual([]);
      expect(w.vm.cachedLabelOptions).toEqual([]);
      w.unmount();
    });
  });

  describe("Form Data Management", () => {
    beforeEach(() => {
      wrapper.vm.model = mockBatchInstance;
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Title: { value: "Changed", action: "update", mixed: false },
        Caption: { value: "Original", action: "none", mixed: false },
      };
    });

    it("should correctly detect unsaved changes true/false", async () => {
      expect(wrapper.vm.hasUnsavedChanges()).toBe(true);
      wrapper.vm.formData = {
        Title: { value: "Original", action: "none" },
        Caption: { value: "Original", action: "none" },
      };
      expect(wrapper.vm.hasUnsavedChanges()).toBe(false);
    });

    it("should filter form data correctly", () => {
      const filtered = wrapper.vm.getFilteredFormData();

      expect(filtered).toEqual({
        Title: { action: "update", mixed: false, value: "Changed" },
      });
    });
  });

  describe("Location Functionality", () => {
    beforeEach(() => {
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Lat: { value: 37.7749, action: "none", mixed: false },
        Lng: { value: -122.4194, action: "none", mixed: false },
      };
      wrapper.vm.previousFormData = {
        Lat: { value: 40.7128 },
        Lng: { value: -74.006 },
      };
    });

    it("should handle location updates", () => {
      const newCoords = [40.7128, -74.006];
      wrapper.vm.updateLatLng(newCoords);

      expect(wrapper.vm.formData.Lat.value).toBe(40.7128);
      expect(wrapper.vm.formData.Lng.value).toBe(-74.006);
    });

    it("should handle location deletion", () => {
      wrapper.vm.onLocationDelete();

      expect(wrapper.vm.deletedFields.Lat).toBe(true);
      expect(wrapper.vm.deletedFields.Lng).toBe(true);
      expect(wrapper.vm.formData.Lat.value).toBe(0);
      expect(wrapper.vm.formData.Lng.value).toBe(0);
    });

    it("should handle location undo", () => {
      wrapper.vm.onLocationUndo();

      expect(wrapper.vm.deletedFields.Lat).toBe(false);
      expect(wrapper.vm.deletedFields.Lng).toBe(false);
      expect(wrapper.vm.formData.Lat.action).toBe("none");
      expect(wrapper.vm.formData.Lng.action).toBe("none");
    });

    it("should open location dialog", () => {
      wrapper.vm.adjustLocation();
      expect(wrapper.vm.locationDialog).toBe(true);
    });
  });

  describe("Save Functionality", () => {
    beforeEach(() => {
      wrapper.vm.model = mockBatchInstance;
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Title: { value: "New Title", action: "update", mixed: false },
        Caption: { value: "New Caption", action: "update", mixed: false },
      };
    });

    it("should save changes successfully", async () => {
      await wrapper.vm.save(false);

      expect(mockBatchInstance.save).toHaveBeenCalled();
      expect(wrapper.vm.$notify.success).toHaveBeenCalledWith("Changes successfully saved");
      expect(wrapper.vm.saving).toBe(false);
    });

    it("should handle save errors", async () => {
      mockBatchInstance.save.mockRejectedValue(new Error("Save failed"));

      await wrapper.vm.save(false);

      expect(wrapper.vm.$notify.error).toHaveBeenCalledWith("Failed to save changes");
      expect(wrapper.vm.saving).toBe(false);
    });

    // Vue 3's component proxy intercepts $refs reads; standard assignment
    // doesn't stick. Inject the mock into the internal instance's refs
    // object (vm.$.refs) so save()'s `this.$refs.form.validate` resolves
    // to the spy.
    const overrideFormRef = (vm, validate) => {
      vm.$.refs.form = { validate };
    };

    it("blocks the batch save and notifies when form validation fails", async () => {
      const validate = vi.fn().mockResolvedValue({ valid: false });
      overrideFormRef(wrapper.vm, validate);

      await wrapper.vm.save(false);

      expect(validate).toHaveBeenCalled();
      expect(mockBatchInstance.save).not.toHaveBeenCalled();
      expect(wrapper.vm.$notify.error).toHaveBeenCalledWith("Changes could not be saved");
    });

    // showLocationInput mounts the dialog with its default slots rendered, so the location input and its ref
    // exist, and sets the position the input stub applies on applyPending.
    const showLocationInput = async (pending) => {
      locationPending = pending;
      locationApplyCalls = 0;
      onTestFinished(() => {
        locationPending = null;
      });
      wrapper.unmount();
      wrapper = shallowMount(PPhotoBatchEdit, {
        props: { visible: true, selection: mockSelection, openDate: vi.fn(), openLocation: vi.fn(), editPhoto: vi.fn() },
        global: {
          renderStubDefaultSlot: true,
          mocks: { $lightbox: { openView: vi.fn() }, $vuetify: { display: { mdAndDown: false } } },
          stubs: { PMetaLocationInput: locationInputStub, PMetaLocationDialog: true, PInputChipSelector: true },
        },
      });
      await flushPromises();
      wrapper.vm.model = mockBatchInstance;
      wrapper.vm.values = { ...mockValues };
      wrapper.vm.setFormData();
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Title: { value: "New Title", action: "update", mixed: false },
        Lat: { value: 52.52, action: "none", mixed: false },
        Lng: { value: 13.405, action: "none", mixed: false },
      };
      await nextTick();
      expect(wrapper.find(".p-meta-location-input").exists()).toBe(true);
    };

    it("saves pending typed coordinates with the batch", async () => {
      await showLocationInput([48.8566, 2.3522]);

      await wrapper.vm.save(false);

      expect(locationApplyCalls).toBe(1);
      expect(mockBatchInstance.save).toHaveBeenCalled();
      const saved = mockBatchInstance.save.mock.calls.at(-1)[1];
      expect(saved.Lat).toEqual(expect.objectContaining({ value: 48.8566, action: "update" }));
      expect(saved.Lng).toEqual(expect.objectContaining({ value: 2.3522, action: "update" }));
    });

    it("leaves validation and the message line of the location input to its defaults", async () => {
      await showLocationInput(null);

      const attributes = wrapper.findComponent(locationInputStub).attributes();
      expect(attributes).not.toHaveProperty("hide-details");
      expect(attributes).not.toHaveProperty("validate-on");
    });

    it("saves the batch without coordinates when none are pending", async () => {
      await showLocationInput(null);

      await wrapper.vm.save(false);

      expect(locationApplyCalls).toBe(1);
      const saved = mockBatchInstance.save.mock.calls.at(-1)[1];
      expect(saved.Lat?.action).not.toBe("update");
      expect(saved.Lng?.action).not.toBe("update");
    });

    it("proceeds with the batch save when form validation passes", async () => {
      const validate = vi.fn().mockResolvedValue({ valid: true });
      overrideFormRef(wrapper.vm, validate);

      await wrapper.vm.save(false);

      expect(validate).toHaveBeenCalled();
      expect(mockBatchInstance.save).toHaveBeenCalled();
    });
  });

  describe("Form Field Updates", () => {
    beforeEach(() => {
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Title: { value: "Test", action: "none", mixed: false },
      };
      wrapper.vm.previousFormData = {
        Title: { value: "Original", action: "none" },
      };
    });

    it("should handle text field changes", () => {
      wrapper.vm.changeValue("New Title", "text-field", "Title");

      expect(wrapper.vm.formData.Title.value).toBe("New Title");
      expect(wrapper.vm.formData.Title.action).toBe("update");
    });

    it("should reset action when value returns to original", () => {
      wrapper.vm.changeValue("Original", "text-field", "Title");

      expect(wrapper.vm.formData.Title.value).toBe("Original");
      expect(wrapper.vm.formData.Title.action).toBe("none");
    });
  });

  describe("Selection Management", () => {
    beforeEach(() => {
      wrapper.vm.model = mockBatchInstance;
    });

    it("should handle photo opening", () => {
      wrapper.vm.openPhoto(0);
      expect(wrapper.vm.$lightbox.openView).toHaveBeenCalledWith(wrapper.vm, 0);
    });
  });

  describe("Lightbox context", () => {
    beforeEach(() => {
      wrapper.vm.model = mockBatchInstance;
    });

    it("should build context with thumbs and disable edit", () => {
      const thumbMock = [{ UID: "uid1" }, { UID: "uid2" }];
      const spy = vi.spyOn(Thumb, "fromPhotos").mockReturnValue(thumbMock);

      const ctx = wrapper.vm.getLightboxContext(1);

      expect(spy).toHaveBeenCalledWith(mockBatchInstance.models);
      expect(ctx.models).toBe(thumbMock);
      expect(ctx.index).toBe(1);
      expect(ctx.allowEdit).toBe(false);
      expect(ctx.allowSelect).toBe(false);
      expect(ctx.context).toBe(contexts.BatchEdit);
    });

    it("should clamp invalid index to first photo", () => {
      const thumbMock = [{ UID: "uid1" }];
      const spy = vi.spyOn(Thumb, "fromPhotos").mockReturnValue(thumbMock);

      const ctx = wrapper.vm.getLightboxContext(5);

      expect(ctx.index).toBe(0);
      expect(ctx.allowSelect).toBe(false);
    });
  });

  describe("Date Validation", () => {
    beforeEach(() => {
      wrapper.vm.formData = {
        ...wrapper.vm.formData,
        Year: { value: 2023, mixed: false },
        Month: { value: 2, mixed: false },
        Day: { value: 30, mixed: false, action: "update" },
      };
      wrapper.vm.actions = { update: "update", none: "none" };
    });

    it("should clamp day when date is resolvable", () => {
      wrapper.vm.clampBatchDayIfResolvable();

      // February 2023 has 28 days, so day should be clamped to 28
      expect(wrapper.vm.formData.Day.value).toBe(28);
      expect(wrapper.vm.formData.Day.action).toBe("update");
    });

    it("should not clamp when date is not resolvable", () => {
      wrapper.vm.formData.Year.mixed = true; // Make it non-resolvable

      wrapper.vm.clampBatchDayIfResolvable();

      // Should remain unchanged
      expect(wrapper.vm.formData.Day.value).toBe(30);
    });
  });

  describe("Component Lifecycle", () => {
    beforeEach(() => {
      wrapper.vm.fetchAvailableOptions = vi.fn().mockResolvedValue();
    });

    it("should initialize data when visible becomes true", async () => {
      await wrapper.setProps({ visible: true });
      await nextTick();
      await wrapper.vm.afterEnter();
      expect(mockBatchInstance.load).toHaveBeenCalledWith(mockSelection);
    });

    it("should emit close event", () => {
      wrapper.vm.close();
      expect(wrapper.emitted("close")).toBeTruthy();
    });
  });

  describe("Country field read-only when coordinates are set", () => {
    beforeEach(() => {
      wrapper.vm.values = { ...mockValues };
      wrapper.vm.setFormData();
    });

    it("is not read-only when both Lat/Lng are zero", () => {
      wrapper.vm.formData.Lat.value = 0;
      wrapper.vm.formData.Lng.value = 0;
      expect(wrapper.vm.isCountryReadOnly).toBe(false);
    });

    it("is read-only when Lat is non-zero", () => {
      wrapper.vm.formData.Lat.value = 37.5;
      wrapper.vm.formData.Lng.value = 0;
      expect(wrapper.vm.isCountryReadOnly).toBe(true);
    });

    it("is read-only when Lng is non-zero", () => {
      wrapper.vm.formData.Lat.value = 0;
      wrapper.vm.formData.Lng.value = -122.4;
      expect(wrapper.vm.isCountryReadOnly).toBe(true);
    });
  });

  describe("Mixed vs Identical Display", () => {
    beforeEach(() => {
      // Ensure component has model values and formData initialized
      wrapper.vm.values = { ...mockValues };
      wrapper.vm.setFormData();
    });

    it("shows 'mixed' placeholder for text fields when values differ", () => {
      // Caption is mixed in mockValues
      const field = wrapper.vm.getFieldData("text-field", "Caption");
      expect(field.placeholder).toBe(Mixed.Placeholder());
      expect(field.persistent).toBe(true);
    });

    it("shows actual value for text fields when identical across selection", () => {
      wrapper.vm.values.Title = { value: "Same Title", mixed: false };
      wrapper.vm.setFormData();

      const field = wrapper.vm.getFieldData("text-field", "Title");
      expect(field.value).toBe("Same Title");
      expect(field.placeholder).toBe("");
    });

    it("shows 'mixed' placeholder and option for select fields (Year)", () => {
      wrapper.vm.values.Year.mixed = true;
      wrapper.vm.setFormData();

      const field = wrapper.vm.getFieldData("select-field", "Year");
      expect(field.placeholder).toBe(Mixed.Placeholder());
      expect(field.items.find((i) => i.value === Mixed.ID)).toBeTruthy();
    });

    it("boolean toggles include 'Mixed' option and current value is 'mixed' when mixed", () => {
      wrapper.vm.values.Favorite.mixed = true;
      wrapper.vm.setFormData();

      const options = wrapper.vm.toggleOptions("Favorite");
      expect(options.some((o) => o.value === Mixed.String)).toBe(true);
      expect(wrapper.vm.getToggleValue("Favorite")).toBe(Mixed.String);
    });

    it("location placeholder shows 'mixed' when coordinates differ", () => {
      wrapper.vm.values.Lat = { value: 0, mixed: true };
      wrapper.vm.values.Lng = { value: 0, mixed: true };
      wrapper.vm.setFormData();

      expect(wrapper.vm.locationPlaceholder).toBe(Mixed.Placeholder());
    });
  });

  describe("Delete and Undo indicators", () => {
    beforeEach(() => {
      // Initialize with concrete values so delete is available
      wrapper.vm.values = {
        ...mockValues,
        Title: { value: "Some Title", mixed: false },
        Altitude: { value: 123, mixed: false },
      };
      wrapper.vm.setFormData();
    });

    it("shows delete icon for text field, then shows <deleted> + undo after delete", () => {
      // Delete icon visible before deleting
      expect(wrapper.vm.getIcon("text-field", "Title")).toBe("mdi-close-circle");

      // Click delete icon
      wrapper.vm.toggleField("text-field", "Title");

      // Now undo icon should be visible and placeholder should show <deleted>
      expect(wrapper.vm.getIcon("text-field", "Title")).toBe("mdi-undo");
      const field = wrapper.vm.getFieldData("text-field", "Title");
      expect(field.placeholder).toBe(Deleted.Placeholder());
      expect(field.persistent).toBe(true);
      expect(wrapper.vm.deletedFields.Title).toBe(true);

      // Click undo icon
      wrapper.vm.toggleField("text-field", "Title");
      expect(wrapper.vm.deletedFields.Title).toBe(false);
      expect(wrapper.vm.formData.Title.action).toBe("none");
      expect(wrapper.vm.getIcon("text-field", "Title")).toBe("mdi-close-circle");
    });

    it("shows delete icon for numeric field, then undo after delete", () => {
      // Delete icon visible before deleting
      expect(wrapper.vm.getIcon("input-field", "Altitude")).toBe("mdi-close-circle");

      // Click delete icon
      wrapper.vm.toggleField("input-field", "Altitude");

      // Now undo icon should be visible and value should be zeroed
      expect(wrapper.vm.getIcon("input-field", "Altitude")).toBe("mdi-undo");
      expect(wrapper.vm.formData.Altitude.value).toBe(0);

      // Undo
      wrapper.vm.toggleField("input-field", "Altitude");
      expect(wrapper.vm.formData.Altitude.value).toBe(123);
      expect(wrapper.vm.getIcon("input-field", "Altitude")).toBe("mdi-close-circle");
    });

    it("names the button by the action it performs", () => {
      expect(wrapper.vm.fieldAction("text-field", "Title")).toEqual({ icon: "mdi-close-circle", label: "Clear" });
      wrapper.vm.toggleField("text-field", "Title");
      expect(wrapper.vm.fieldAction("text-field", "Title")).toEqual({ icon: "mdi-undo", label: "Undo" });
      wrapper.vm.values = { ...wrapper.vm.values, Caption: { value: "", mixed: false } };
      wrapper.vm.setFormData();
      expect(wrapper.vm.fieldAction("text-field", "Caption")).toBeNull();
    });
  });

  describe("Validation Rules", () => {
    // Locks each inline-text field to the backend VARCHAR cap on
    // PhotoMaxLength so a future bare $config.get('clip') regression
    // (which would cap at 160 instead of the real ceiling) fails here.
    it("exposes PhotoMaxLength and validates each inline-text field at its real cap", () => {
      const m = wrapper.vm.PhotoMaxLength;
      expect(m).toEqual({
        Title: 200,
        Caption: 4096,
        Subject: 1024,
        Artist: 1024,
        Copyright: 1024,
        License: 1024,
        Keywords: 2048,
        Notes: 2048,
        Exposure: 64,
      });

      const cases = [
        ["Title", m.Title],
        ["Caption", m.Caption],
        ["Subject", m.Subject],
        ["Copyright", m.Copyright],
        ["Artist", m.Artist],
        ["License", m.License],
      ];

      for (const [label, cap] of cases) {
        const [, rule] = wrapper.vm.rules.text(false, 0, cap, label);
        expect(rule("a".repeat(cap))).toBe(true);
        expect(rule("a".repeat(cap + 1))).toBe(`${label} is too long`);
      }
    });

    // Batch fields can be in Mixed state — getFieldData binds the empty
    // string for mixed text inputs. rules.text short-circuits on the
    // empty value via maxLen's null-safety, so the rule passes without
    // a Mixed-aware branch in the form.
    it("passes the rule on empty Mixed-state values", () => {
      const [, rule] = wrapper.vm.rules.text(false, 0, wrapper.vm.PhotoMaxLength.Caption, "Caption");
      expect(rule("")).toBe(true);
      expect(rule(null)).toBe(true);
      expect(rule(undefined)).toBe(true);
    });
  });
});
