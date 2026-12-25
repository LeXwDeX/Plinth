type SkillStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

function storageKey(ownerId: string, sessionId: string): string {
  return `plinth:session-skill:${JSON.stringify([ownerId, sessionId])}`;
}

export function readSessionSkill(storage: SkillStorage, ownerId: string, sessionId: string): string | null {
  try {
    const value: unknown = JSON.parse(storage.getItem(storageKey(ownerId, sessionId)) ?? 'null');
    return typeof value === 'string' && value.trim() ? value : null;
  } catch {
    return null;
  }
}

/** Whether the person last chose to use no Skill here (stored as an empty ID); a one-shot Skill that was spent stores nothing. */
export function declinedSessionSkill(storage: SkillStorage, ownerId: string, sessionId: string): boolean {
  try {
    return storage.getItem(storageKey(ownerId, sessionId)) === '""';
  } catch {
    return false;
  }
}

/** `id` is `''` when the person chose to use no Skill, and null when there is simply none. */
export function writeSessionSkill(storage: SkillStorage, ownerId: string, sessionId: string, id: string | null): void {
  try {
    const key = storageKey(ownerId, sessionId);
    if (id !== null) storage.setItem(key, JSON.stringify(id));
    else storage.removeItem(key);
  } catch {
    // Browser storage can be disabled or full; selection still works in memory.
  }
}
