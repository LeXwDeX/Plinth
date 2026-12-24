/** The `last_run` the server puts on each format, from the facts the step fixtures already state (#1398). */
export function withLastRuns(formats: ReadonlyArray<Record<string, unknown>>, steps: ReadonlyArray<object>): Array<Record<string, unknown>> {
  return formats.map((format) => {
    const step = steps.find((candidate) => (candidate as { formats: string[] }).formats.includes(String(format.id))) as Record<string, unknown> | undefined;
    if (!step || (step.state !== 'FAILED' && !step.previous_failure)) return format;
    const refetch = step.refetch as { eligible?: boolean; failed?: number; task_id?: string; formats?: string[] } | undefined;
    const fetched = refetch?.formats ?? (step.formats as string[]);
    const open = refetch?.eligible === true && !refetch.failed && !refetch.task_id && fetched.includes(String(format.id));
    return {
      ...format,
      last_run: {
        ...(step.charged_credits ? { charge: 'charged', credits: step.charged_credits } : {}),
        ...(step.charged_amount ? { charge: 'charged', amount: step.charged_amount } : {}),
        ...(open ? { refetch_task_id: step.result_task_id, refetch_formats: fetched } : {}),
      },
    };
  });
}
