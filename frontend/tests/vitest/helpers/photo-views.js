import { vi } from "vitest";
import { shallowMount } from "@vue/test-utils";

// createPhotoStub returns a minimal photo for mounting the cards, mosaic and list views.
export function createPhotoStub(overrides = {}) {
  return {
    ID: 1,
    UID: "ps123",
    Title: "Sample",
    Caption: "",
    Quality: 5,
    Type: "image",
    Year: 0,
    CameraID: 0,
    Iso: 0,
    LensID: 0,
    FocalLength: 0,
    Country: "zz",
    Favorite: false,
    Private: false,
    CameraMake: "",
    CameraModel: "",
    classes: () => "",
    thumbnailUrl: () => "/thumb.jpg",
    isStack: () => false,
    getOriginalName: () => "IMG_0001.JPG",
    getDateString: () => "Sunday, July 8, 2012",
    shortDateString: () => "Jul 8, 2012",
    getImageInfo: () => "10 MP",
    getVideoInfo: () => "00:03",
    getVectorInfo: () => "PDF",
    locationInfo: () => "Unknown",
    getHiddenReason: () => "",
    ...overrides,
  };
}

// createViewConfig returns a $config mock whose feature flags default to enabled.
export function createViewConfig({ features = {}, showTitles = true } = {}) {
  const flags = { places: true, private: true, download: true, archive: true, favorites: true, ...features };

  return {
    getSettings: () => ({
      features: flags,
      search: {
        showTitles,
        showCaptions: true,
      },
    }),
    feature: (name) => flags[name] !== false,
    allow: () => true,
    get: () => false,
    values: { settings: { features: flags } },
  };
}

// mountPhotoView shallow-mounts a photo view component with one photo and the given config.
export function mountPhotoView(component, { context, photo = createPhotoStub(), config = createViewConfig(), isSharedView = false } = {}) {
  return shallowMount(component, {
    props: {
      photos: [photo],
      context,
      filter: { order: "newest" },
      selectMode: false,
      isSharedView,
      openPhoto: vi.fn(),
      editPhoto: vi.fn(),
      openDate: vi.fn(),
      openLocation: vi.fn(),
    },
    global: {
      mocks: {
        $config: config,
      },
      stubs: {
        IconLivePhoto: true,
      },
    },
  });
}

// stubIntersectionObserver installs a no-op IntersectionObserver, which jsdom does not provide.
export function stubIntersectionObserver() {
  global.IntersectionObserver = class IntersectionObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}
