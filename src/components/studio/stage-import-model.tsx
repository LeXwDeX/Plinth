'use client';

import { useProductSchema } from '@/components/product-schema-provider';
import { ActionButton } from '@/components/studio/action-button';
import { pickModelFiles } from '@/components/workspace/model-import-drop';
import { useModelImportAvailable } from '@/hooks/use-model-import-offering';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { modelImportTextValues } from '@/lib/workspace/model-import-files';
import type { ActionView } from '@/lib/workspace/stage-actions';

/**
 * 舞台头的「导入模型」(#950)：选文件即导入，免费、不调用模型、不出批准卡（人自己点的一步，沿用 #313 的直接提交），
 * 成功后模型直接成为舞台上的当前对象。它和拖入窗口、失败提示里的「重新选择文件」是同一条导入路径
 * （`pickModelFiles` → `importDroppedModels`）。按钮的图标、文字来自舞台动作表的 `view`；悬停说明里的格式与体积
 * 上限取自 Schema 的 `model_import`，这里不写第二份。舞台是 3D 模型、图片或空画板时都有这个入口。
 * 导入 Offering 运行时不可用（读到的 Offering 里没有可用的）时按钮置灰并在悬停说明里写原因（Schema 文案），不让人选完
 * 文件才被告知（#1068）；拖入窗口的提示层同样不再承诺“松开即导入”。没读到（加载中、读取失败）时不置灰，由导入本身说明。
 */
export function StageImportModelAction({ view }: { view: ActionView }) {
  const { schema } = useProductSchema();
  const described = { ...view, hint: formatSchemaText(view.hint, modelImportTextValues(schema)) };
  const unavailable = useModelImportAvailable(schema) === false;
  return (
    <ActionButton
      view={described}
      onAct={() => pickModelFiles(schema)}
      disabled={unavailable}
      disabledReason={unavailable ? schemaText(schema, 'ui.unavailable.reason.stage.import_unavailable') : undefined}
    />
  );
}
