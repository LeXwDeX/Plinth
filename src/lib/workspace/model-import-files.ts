import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { formatSizeLimit } from '@/lib/size-text';

/**
 * Which dropped files are 3D models to import (#955). The formats and the byte ceiling are the Schema's
 * `runtime.input_assets.model_import` declaration (#949, #953); this file keeps no table of its own, so a format the
 * Schema does not list (`.3mf`, `.usdz`) is simply "not a model we import" and a format it adds is taken at once.
 */

/** The import capability (Go `schema.ModelImport`): a stable identity, declared in the Schema's `capabilities`. */
export const MODEL_IMPORT_CAPABILITY = 'model-import';

export type ModelImportProfile = NonNullable<ProductSchema['runtime']['input_assets']['model_import']>;
export type ModelImportFormat = ModelImportProfile['formats'][number];

/** The declared import profile, or undefined when the Schema declares no import (nothing is then a model). */
export function modelImportProfile(schema: Pick<ProductSchema, 'runtime'>): ModelImportProfile | undefined {
  return schema.runtime.input_assets.model_import;
}

/**
 * A model to import by its extension. The extension decides, not the media type: a browser sends no type or
 * `application/octet-stream` for most 3D files, and the server reads the same way (#953).
 */
export function isImportModelFile(file: Pick<File, 'name'>, profile: ModelImportProfile | undefined): boolean {
  const name = file.name.toLowerCase();
  return (profile?.formats ?? []).some((format) => name.endsWith(format.extension.toLowerCase()));
}

/** The formats the Schema lists, as a person reads them (`GLB`, `GLTF`, ... in the Schema's order), joined by the Schema's separator. */
export function modelImportFormatsText(profile: ModelImportProfile | undefined, separator: string): string {
  return (profile?.formats ?? []).map((format) => format.extension.replace(/^\./, '').toUpperCase()).join(separator);
}

/** The import ceiling as stated in a refusal (decimal MB, rounded down like every limit shown to people). */
export function modelImportLimitText(profile: ModelImportProfile | undefined): string {
  return profile ? formatSizeLimit(profile.max_bytes) : '';
}

/** The placeholders of the Schema texts that name what can be dropped: `{formats}` and `{limit}`. */
export function modelImportTextValues(schema: Pick<ProductSchema, 'runtime' | 'content'>): { formats: string; limit: string } {
  const profile = modelImportProfile(schema);
  return { formats: modelImportFormatsText(profile, schemaText(schema as ProductSchema, 'ui.studio.window_drop.format_separator')), limit: modelImportLimitText(profile) };
}
