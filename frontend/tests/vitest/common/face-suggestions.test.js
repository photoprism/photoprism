import { afterEach, describe, expect, it, vi } from "vitest";
import { $session } from "app/session";
import $api from "common/api";
import { getAppStorage } from "common/storage";
import { faceSuggestions, rememberFacePerson } from "common/face-suggestions";
import Face from "model/face";
import Marker from "model/marker";

const people = Object.freeze([{ UID: "a", Name: "Alex" }, { UID: "b", Name: "Beth" }, { UID: "c", Name: "Chris" }]);
const user = "user1";
const other = "user2";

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

  it.each([{ Model: Face }, { Model: Marker }])("keeps a pending $Model.name save with the account that submitted it", async ({ Model }) => {
    const account = vi.spyOn($session, "getUserUID").mockReturnValue(user);
    const response = Promise.withResolvers();
    vi.spyOn($api, "put").mockReturnValueOnce(response.promise);
    const save = new Model({ Name: "Beth", UID: "ms6sg6b2h8njw0sx", MarkerUID: "ms6sg6b2h8njw0sx" }).setName();

    account.mockReturnValue(other);
    response.resolve({ data: { Name: "Beth", SubjUID: "b" } });
    await save;

    expect(getAppStorage().getItem("people.lastAssigned.user1")).toBe("b");
    expect(getAppStorage().getItem("people.lastAssigned.user2")).toBeNull();
    expect(faceSuggestions(people)).toBe(people);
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
