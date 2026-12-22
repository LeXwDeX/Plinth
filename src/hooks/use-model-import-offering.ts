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
 * the callers (without it there is no import at all). A known `false` is read again every
 * `model_import.availability_recheck_milliseconds` of the Schema (#1203; besides on focus and reconnect), so an import that comes
 * back while the page stays open re-enables the button without a reload; a known `true` is not polled (#1166).
 */
export function useModelImportAvailable(schema: ProductSchema): boolean | undefined {
  const profile = modelImportProfile(schema);
  const { data } = useSWR<boolean>(
    profile ? ['model-import-offering', schema.revision, schema.runtime.http.routes.offerings] : null,
    async () => pickDefaultOffering(await fetchCapabilityOfferings(schema, MODEL_IMPORT_CAPABILITY)) !== null,
    { refreshInterval: (latest) => (latest === false ? profile?.availability_recheck_milliseconds ?? 0 : 0) },
  );
  return data;
}
