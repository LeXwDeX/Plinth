import { useMemo, useState } from 'react';

import type { OfferingWire } from '@/lib/agent-offerings';
import {
  multiviewEntryOffered, multiviewLockNote, multiviewOffering, multiviewOfferings, type MultiviewLockNote, type MultiviewOffering,
} from '@/lib/workspace/multiview-upload';

/** The 用作多视角 entry and panel of the pictures attached now (#721, #1392). */
export interface MultiviewUpload {
  /** Every available model that takes several views: what the panel's 这次用哪个模型 lists. */
  targets: MultiviewOffering[];
  /** The model this one is made with: the one chosen on the panel, else the picked 3D model, else the default. */
  target: MultiviewOffering | null;
  /** Set when the target is not the 3D model the person picked (#373). */
  note: MultiviewLockNote | null;
  offered: boolean;
  open: boolean;
  toggle: () => void;
  close: () => void;
  /** Uses another model for these pictures only: the session's picked 3D model is never touched (#1392). */
  chooseModel: (modelId: string) => void;
}

/**
 * #721: the panel opens only after the person presses the entry, for the pictures attached then; other pictures close
 * it again. #1392: the model chosen on it belongs to the same pictures and goes when it closes.
 */
export function useMultiviewUpload(
  offeringsByCapability: Record<string, OfferingWire[]> | undefined, pickedModelId: string | null | undefined, images: readonly string[], editing: boolean,
): MultiviewUpload {
  const [opened, setOpened] = useState<{ pictures: string; modelId?: string } | null>(null);
  const offerings = useMemo(() => Object.values(offeringsByCapability ?? {}).flat(), [offeringsByCapability]);
  const targets = useMemo(() => multiviewOfferings(offerings), [offerings]);
  const pictures = images.join('\n');
  const offered = multiviewEntryOffered(targets, images.length, editing);
  const open = offered && opened?.pictures === pictures;
  const chosen = open ? opened?.modelId : undefined;
  const target = useMemo(
    () => targets.find((item) => item.offering.model_id === chosen) ?? multiviewOffering(offerings, pickedModelId ?? undefined),
    [targets, offerings, chosen, pickedModelId],
  );
  const note = useMemo(() => (target ? multiviewLockNote(offerings, target, pickedModelId) : null), [offerings, target, pickedModelId]);
  return {
    targets, target, note, offered, open,
    toggle: () => setOpened(open ? null : { pictures }),
    close: () => setOpened(null),
    chooseModel: (modelId) => setOpened({ pictures, modelId }),
  };
}
