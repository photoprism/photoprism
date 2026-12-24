import { afterEach, describe, expect, it, vi } from "vitest";
import { getAppStorage } from "common/storage";
import { faceSuggestions, rememberFacePerson } from "common/face-suggestions";

const people = Object.freeze([{ UID: "a", Name: "Alex" }, { UID: "b", Name: "Beth" }, { UID: "c", Name: "Chris" }]);
const user = { getUserUID: () => "user1" };
const other = { getUserUID: () => "user2" };

describe("Face identification suggestions", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    getAppStorage().removeItem("people.lastAssigned.user1");
    getAppStorage().removeItem("people.lastAssigned.user2");
  });

  it("persists one ID per account and preserves the order and identity of all other suggestions", () => {
    rememberFacePerson("b", user);
    rememberFacePerson("c", user);
    rememberFacePerson("b", other);
    expect(getAppStorage().getItem("people.lastAssigned.user1")).toBe("c");
    expect(faceSuggestions(people, user)).toEqual([people[2], people[0], people[1]]);
    expect(faceSuggestions(people, other)).toEqual([people[1], people[0], people[2]]);
    const reduced = people.slice(0, 2);
    expect(faceSuggestions(reduced, user)).toBe(reduced);
    expect(faceSuggestions(people, null)).toBe(people);
    expect(faceSuggestions([], user)).toEqual([]);
  });

  it("keeps suggestions usable when browser storage is unavailable", () => {
    const deny = () => {
      throw new Error("Storage disabled");
    };
    vi.spyOn(getAppStorage(), "setItem").mockImplementation(deny);
    vi.spyOn(getAppStorage(), "getItem").mockImplementation(deny);
    rememberFacePerson("c", user);
    rememberFacePerson("", user);
    expect(faceSuggestions(people, user)[0]).toBe(people[2]);
    expect(faceSuggestions(people, other)).toBe(people);
  });
});
