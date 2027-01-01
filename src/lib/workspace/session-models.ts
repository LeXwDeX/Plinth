import type { ProductSchema } from '@/lib/product-schema';
import type { WorkspaceModelChoice } from '@/lib/workspace/model-choices';
import { retiredPick, type RetiredGenerationModel } from '@/lib/workspace/retired-models';
import type { WorkspaceDomain } from '@/store/workspace-store';

const DOMAINS: WorkspaceDomain[] = ['image', 'model-3d'];

/** #1452: the session member with the person's pick for a domain, or undefined when the server keeps none per session. */
export function sessionPickField(schema: ProductSchema, domain: WorkspaceDomain): string | undefined {
  const { routes } = schema.runtime.http;
  const fields = schema.chat.api.response_fields;
  return domain === 'image'
    ? (routes.chat_session_model2d && fields.explicit_model_2d) || undefined
    : (routes.chat_session_model3d && fields.explicit_model_3d) || undefined;
}

/**
 * #318: the models to restore when a session is opened. The session read
 * reports the model last sent in each domain; a browser that has no pick of
 * its own for a domain (a new device, cleared site data) takes it, but only
 * while that model is still offered. A local pick is never replaced, and a
 * domain whose choices have not loaded yet is left for a later pass. A recorded model the Schema lists as
 * retired is restored as its successor while that is offered (#329).
 */
export function restorableSessionModels(
  local: Record<WorkspaceDomain, string | null>,
  recorded: Readonly<Record<string, string>> | undefined,
  choices: Partial<Record<WorkspaceDomain, readonly string[] | undefined>>,
  retired?: readonly RetiredGenerationModel[],
): Partial<Record<WorkspaceDomain, string>> {
  const restored: Partial<Record<WorkspaceDomain, string>> = {};
  if (!recorded) return restored;
  for (const domain of DOMAINS) {
    const offered = choices[domain];
    let model: string | undefined = recorded[domain];
    if (model && offered && !offered.includes(model)) {
      const successor = retired?.find((item) => item.model_id === model)?.successor_model_id;
      model = successor && offered.includes(successor) ? successor : undefined;
    }
    if (local[domain] || !model || !offered?.includes(model)) continue;
    restored[domain] = model;
  }
  return restored;
}

/**
 * #1452: the session API also takes a pick as an Offering ID or as provider/model, while the page compares model IDs.
 * Returns the model ID such a pick names, or undefined when the pick already is one or names nothing on offer.
 */
export function pickedModelID(picked: string | null, choices: readonly WorkspaceModelChoice[]): string | undefined {
  if (!picked || choices.some((choice) => choice.model_id === picked)) return undefined;
  return choices.find((choice) => `${choice.provider_id}/${choice.model_id}` === picked
    || choice.offerings.some((offering) => offering.id === picked))?.model_id;
}

/**
 * #1489: an Offering ID pins its model for that Offering's capability only; the other capabilities stay open. Returns that
 * capability and the model (the successor for a retired model's Offering), or undefined when the pick is a whole model.
 */
export function pinnedCapability(
  picked: string | null | undefined,
  choices: readonly WorkspaceModelChoice[],
  retired: readonly RetiredGenerationModel[] | undefined,
): { modelId: string; capability: string } | undefined {
  if (!picked) return undefined;
  const offering = choices.flatMap((choice) => choice.offerings).find((item) => item.id === picked);
  if (offering) return { modelId: offering.model_id, capability: offering.capability };
  const old = retiredPick(retired, picked);
  const capability = old?.capability;
  if (!old || !capability) return undefined;
  const successor = choices.find((choice) => choice.provider_id === old.entry.provider_id
    && choice.model_id === old.entry.successor_model_id && choice.capabilities.includes(capability));
  return successor && { modelId: successor.model_id, capability };
}
