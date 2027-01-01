/**
 * #329: a generation model that is no longer offered, and the model that replaces it (Schema
 * `runtime.frontend.retired_generation_models`). A saved or restored pick of a retired model moves to the
 * successor while the successor is offered, and the workspace says so; frozen tasks keep their model.
 */
export interface RetiredGenerationModel {
  provider_id: string;
  model_id: string;
  model_name: string;
  successor_model_id: string;
  /** The retired model's Offering IDs by capability; the public Schema names every one the server still moves. */
  offering_ids?: Readonly<Record<string, string>>;
}

/**
 * The retired model a pick names: by model ID, or, stored through the API, by provider/model or by an Offering ID, which
 * pins only its own `capability` (#1489). The server moves the same names to the successor.
 */
export function retiredPick(
  retired: readonly RetiredGenerationModel[] | undefined,
  picked: string,
): { entry: RetiredGenerationModel; capability?: string } | undefined {
  for (const entry of retired ?? []) {
    if (picked === entry.model_id || picked === `${entry.provider_id}/${entry.model_id}`) return { entry };
    const capability = Object.entries(entry.offering_ids ?? {}).find(([, id]) => id === picked)?.[0];
    if (capability) return { entry, capability };
  }
  return undefined;
}

export interface RetiredModelSwitch {
  /** The retired model's display name. */
  from: string;
  /** The successor's model ID. */
  to: string;
  /** The successor's display name. */
  toName: string;
}

/** The switch for a picked model, or null when it is still offered, unknown, or its successor is not offered. */
export function retiredModelSwitch(
  retired: readonly RetiredGenerationModel[] | undefined,
  modelId: string | null,
  choices: ReadonlyArray<{ model_id: string; model_name: string }> | undefined,
): RetiredModelSwitch | null {
  if (!retired || !modelId || !choices) return null;
  if (choices.some((choice) => choice.model_id === modelId)) return null;
  const entry = retiredPick(retired, modelId)?.entry;
  const successor = entry && choices.find((choice) => choice.model_id === entry.successor_model_id);
  return entry && successor ? { from: entry.model_name, to: successor.model_id, toName: successor.model_name } : null;
}

/** The display name of a finished task's model that is no longer offered (#1471); undefined when it is not retired. */
export function retiredModelName(
  retired: readonly RetiredGenerationModel[] | undefined,
  task: { providerId: string; modelId: string } | null,
): string | undefined {
  return retired?.find((item) => item.provider_id === task?.providerId && item.model_id === task.modelId)?.model_name;
}
