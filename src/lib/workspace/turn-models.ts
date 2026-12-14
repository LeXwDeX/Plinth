// The models a chat turn carries: `model` for the stage's domain, `domainModels` for every other domain.
// Only the person's own picks travel (#810): the stage domain's pick is the turn's `model`, the picks of the other
// domains are `domainModels`; with no pick the server chooses the model.
export function turnModels(
  domain: string,
  picks: Readonly<Record<string, string | null | undefined>>,
): { model: string | undefined; domainModels: Record<string, string> } {
  const domainModels = Object.fromEntries(
    Object.entries(picks).filter(
      (entry): entry is [string, string] => entry[0] !== domain && Boolean(entry[1]),
    ),
  );
  return { model: picks[domain] || undefined, domainModels };
}
