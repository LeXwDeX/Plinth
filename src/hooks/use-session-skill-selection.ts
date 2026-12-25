'use client';

import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { declinedSessionSkill, readSessionSkill, writeSessionSkill } from '@/lib/session-skill-storage';

export function useSessionSkillSelection(
  ownerId: string | null,
  sessionId: string | null,
  catalog: ReadonlyArray<{ id: string }> | null,
) {
  const [, update] = useState(0);
  const scope = useRef<{ owner: string | null; selection: Record<string, string | null>; pending: Set<string> }>({ owner: ownerId, selection: {}, pending: new Set() });
  if (scope.current.owner !== ownerId) scope.current = { owner: ownerId, selection: {}, pending: new Set() };
  const selectionRef = useRef(scope.current.selection);
  selectionRef.current = scope.current.selection;

  const remember = useCallback((session: string, id: string | null) => {
    scope.current.pending.delete(session);
    const selection = { ...scope.current.selection, [session]: id };
    scope.current.selection = selection;
    selectionRef.current = selection;
    update((version) => version + 1);
  }, []);

  /** `declined`: the person chose to use no Skill, so a message that is back does not pick its own again. */
  const select = useCallback((session: string, id: string | null, declined = false) => {
    if (!ownerId || scope.current.owner !== ownerId) return;
    remember(session, id);
    try { writeSessionSkill(window.localStorage, ownerId, session, id ?? (declined ? '' : null)); } catch { /* Storage may be blocked. */ }
  }, [ownerId, remember]);

  const mounted = useRef(false);
  const known = useRef(catalog);
  known.current = catalog;
  useLayoutEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  /**
   * Picks the Skill of a message that is back (#1447), unless another is picked, the person chose none since, or it was
   * deleted (#238). A session not opened in this visit, or a column that is gone (a later one may have picked), goes by
   * the stored pick. Before the catalog is read the Skill is checked later, like a stored one.
   */
  const restore = useCallback((session: string, id: string) => {
    if (!ownerId || scope.current.owner !== ownerId) return;
    const deleted = (skillId: string) => known.current !== null && !known.current.some((skill) => skill.id === skillId);
    let now: string | null = null;
    if (mounted.current && Object.hasOwn(scope.current.selection, session)) now = scope.current.selection[session] ?? null;
    else {
      try { now = readSessionSkill(window.localStorage, ownerId, session); } catch { /* Storage may be blocked. */ }
      // Opening the session would drop a stored pick that was deleted, so it does not hold the place. A column that is
      // gone has an old catalog: a later one may have picked a Skill it does not know.
      if (now && mounted.current && deleted(now)) now = null;
    }
    if (now || deleted(id)) return;
    try { if (declinedSessionSkill(window.localStorage, ownerId, session)) return; } catch { /* Storage may be blocked. */ }
    select(session, id);
    if (!known.current) scope.current.pending.add(session);
  }, [ownerId, select]);

  useLayoutEffect(() => {
    if (!ownerId || !sessionId || Object.hasOwn(scope.current.selection, sessionId)) return;
    let saved: string | null = null;
    try { saved = readSessionSkill(window.localStorage, ownerId, sessionId); } catch { /* Storage may be blocked. */ }
    // Only read here: writing it back would forget that the person chose none.
    remember(sessionId, saved);
    if (saved) scope.current.pending.add(sessionId);
  }, [ownerId, sessionId, remember]);

  useEffect(() => {
    if (!sessionId || !catalog || !scope.current.pending.has(sessionId)) return;
    const saved = scope.current.selection[sessionId];
    // An unavailable Skill keeps its selection so it comes back when the model supports it again.
    if (!saved || !catalog.some((skill) => skill.id === saved)) select(sessionId, null);
    else scope.current.pending.delete(sessionId);
  }, [sessionId, catalog, select]);

  return { selection: scope.current.selection, selectionRef, select, restore };
}
