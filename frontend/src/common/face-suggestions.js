import { shallowRef } from "vue";
import { getAppStorage } from "common/storage";

const lastChoice = shallowRef(null);
const keyPrefix = "people.lastAssigned.";

// Remember only the ID from a saved assignment or an accepted batch.
export function rememberFacePerson(uid, session) {
  const user = session?.getUserUID?.();
  if (!user || !uid) {
    return;
  }
  lastChoice.value = { user, uid };
  try {
    getAppStorage().setItem(keyPrefix + user, uid);
  } catch {
    // The current tab can still reuse the choice when browser storage is disabled.
  }
}

// Move one visible suggestion to the front without changing the shared list or name matching.
export function faceSuggestions(people, session) {
  const user = session?.getUserUID?.();
  if (!user || !people?.length) {
    return people;
  }
  let uid = lastChoice.value?.user === user ? lastChoice.value.uid : "";
  if (!uid) {
    try {
      uid = getAppStorage().getItem(keyPrefix + user);
    } catch {
      return people;
    }
  }
  const index = uid ? people.findIndex((person) => person.UID === uid) : -1;
  if (index < 1) {
    return people;
  }
  return [people[index], ...people.slice(0, index), ...people.slice(index + 1)];
}
