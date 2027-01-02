import { shallowRef } from "vue";
import { $session } from "app/session";
import { getAppStorage } from "common/storage";

const lastChoice = shallowRef(null);
const keyPrefix = "people.lastAssigned.";

// rememberFacePerson records the saved subject for the account that submitted the name.
export function rememberFacePerson(uid, userUID) {
  if (!uid || !userUID) {
    return;
  }
  lastChoice.value = { userUID, uid };
  try {
    getAppStorage().setItem(keyPrefix + userUID, uid);
  } catch {
    // Keep the choice in this tab if storage is disabled or full.
  }
}

// faceSuggestions promotes a visible person without reordering the shared list used to match typed names.
export function faceSuggestions(people, userUID = $session.getUserUID()) {
  if (!userUID || !people?.length) {
    return people;
  }

  let uid = lastChoice.value?.userUID === userUID ? lastChoice.value.uid : "";
  if (!uid) {
    try {
      uid = getAppStorage().getItem(keyPrefix + userUID);
    } catch {
      return people;
    }
  }

  const index = uid ? people.findIndex((person) => person.UID === uid) : -1;
  if (index < 1) {
    return people;
  }
  const suggestions = people.slice();
  suggestions.splice(index, 1);
  suggestions.unshift(people[index]);
  return suggestions;
}
