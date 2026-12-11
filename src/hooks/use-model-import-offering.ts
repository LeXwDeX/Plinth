import useSWR from 'swr';

import { fetchCapabilityOfferings, pickDefaultOffering } from '@/lib/agent-offerings';
import type { ProductSchema } from '@/lib/product-schema';
import { MODEL_IMPORT_CAPABILITY, modelImportProfile } from '@/lib/workspace/model-import-files';

/**
 * Whether the import Offering can run right now (#1068): `true` when it has an available Offering, `false` when it
 * has none, `undefined` while that is not known yet (loading, or the offerings could not be read). Only a known
 * `false` greys the stage's import button and drops the "松开即导入" line from the drop layer; an unknown state
 * leaves the import offered, since refusing on a failed read would be a limit with nobody to protect (#700) — the
 * import path itself still says "unavailable" if it is. The Schema's own `model_import` declaration is checked by
 * the callers (without it there is no import at all).
 */
export function useModelImportAvailable(schema: ProductSchema): boolean | undefined {
  const declared = modelImportProfile(schema) !== undefined;
  const { data } = useSWR<boolean>(
    declared ? ['model-import-offering', schema.revision, schema.runtime.http.routes.offerings] : null,
    async () => pickDefaultOffering(await fetchCapabilityOfferings(schema, MODEL_IMPORT_CAPABILITY)) !== null,
  );
  return data;
}
