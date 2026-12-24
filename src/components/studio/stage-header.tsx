'use client';

import { Fragment, type ReactNode } from 'react';
import { Link2 } from 'lucide-react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { ActionButton } from '@/components/studio/action-button';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { KindBadge } from '@/components/studio/kind-badge';
import { StageActionStrip } from '@/components/studio/stage-action-strip';
import { RetextureWithImageAction } from '@/components/studio/retexture-with-image';
import { StageImportModelAction } from '@/components/studio/stage-import-model';
import { useModelProcessingCapabilities } from '@/hooks/use-model-processing-capabilities';
import { useCanvasArtboard } from '@/hooks/use-canvas-artboard';
import { artboardContent } from '@/lib/canvas/export-canvas';
import { selectedImageLayer } from '@/lib/canvas/selected-layer';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { useObjectActions } from '@/hooks/use-object-actions';
import { useStageViewer } from '@/hooks/use-stage-viewer';
import { useThreeViews } from '@/hooks/use-three-views';
import { useWorkspaceOfferings } from '@/hooks/use-workspace-offerings';
import { groupMultiview, multiviewWaitKey, pickMultiviewModel } from '@/lib/workspace/three-view';
import { taskAssetRoute } from '@/lib/workspace/model-formats';
import { modelImportProfile } from '@/lib/workspace/model-import-files';
import { tileOfObject, useSessionVersions } from '@/hooks/use-session-versions';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { boardConvertedTo3D } from '@/lib/canvas/board-conversion';
import { artboardDiffersFromObject } from '@/lib/canvas/current-object';
import { currentObjectLayer, stagePictureOffBoard } from '@/lib/canvas/inpaint-entry';
import { handleOfObject } from '@/lib/workspace/object-handle';
import { HandleTag } from '@/components/chat/handle-tag';
import { useHandleReferences } from '@/hooks/use-handle-references';
import { objectReference } from '@/lib/chat/composer-reference';
import {
  processStepView, stageActionViews, stageKindOf, STAGE_ACTION_GROUPS, withTarget,
  type ActionView, type StageActionId,
} from '@/lib/workspace/stage-actions';
import { objectOfTile } from '@/lib/workspace/version-object';
import { versionLabel } from '@/lib/workspace/version-label';
import { isOlderVersion, primaryParent } from '@/lib/workspace/versions';
import { useCanvasStore } from '@/store/canvas-store';
import { CAPTURE_BLOCK_TEXT, useModelCaptureBlock } from '@/hooks/use-model-capture-block';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type CurrentObject } from '@/store/workspace-store';

const NO_MESSAGES: never[] = [];

/** What clicking a toolbar button does. The Schema decides which buttons exist; the code decides what each id does. */
interface PlainBinding {
  run: () => void;
  variant?: 'ghost' | 'outline';
  disabled?: boolean;
  /** Why it is disabled, written first in its hover hint. */
  reason?: string;
  pressed?: boolean;
  /** The Schema's "acts on" sentence for a state where the button acts on something else. */
  target?: string;
  /** A short visible note beside the button, for a press that acts on more than the picture on the stage (#736). */
  note?: string;
}
/** A button that opens a panel of its own (the face is the same ActionFace). */
interface PanelBinding {
  render: (view: ActionView) => ReactNode;
}
type ActionBinding = PlainBinding | PanelBinding;

/**
 * 舞台头（高 44px）：从左到右四组，组间一条竖线。
 *   身份  类型标记、版本号、对话里的句柄、来源、「旧版本」标签；永不收起。
 *   产出  会产出新版本或调用模型的动作（局部重绘、去背景、转 3D、用这张图换贴图；3D 的截图和各加工步骤）。
 *   输出  发送到对话、导出画板（只用图标）。
 *   查看  比较、大图（只用图标）。
 * 有哪些按钮、顺序、图标、文字、✦ 和悬停说明都来自 Schema 的 `canvas.frontend.stage_actions`（3D 加工步骤来自
 * 当前可用的加工能力）；这里只决定当前状态下哪些按钮出现，以及每个动作 id 点下去做什么。
 * 空间不够时文字先收：只有产出组带文字，且按文字长短分别在更宽的舞台上才显示；输出、查看组始终只有图标。
 * 画板有内容但还没有版本时，身份组写「画板」，产出组有「合并为新版本」和「去背景」（画板上恰好选中一个图片图层才可点，
 * 否则置灰并写原因），输出组有「发送到对话」「导出画板」。
 */
export function StageHeader({ object }: { object: CurrentObject | null }) {
  const { schema } = useProductSchema();
  const { proxyAssetUrl } = useAssetURLRewriter();
  const { viewOnStage, toThreeD, inputPictureToThreeD, multiviewToThreeD, captureToTwoD } = useObjectActions();
  const { offeringsByCapability: modelOfferings } = useWorkspaceOfferings(schema, 'model-3d');
  const pickedModel = useWorkspaceStore((state) => state.modelByDomain['model-3d']);
  const captureBlock = useModelCaptureBlock(object?.taskId);
  const sessionId = useChatStore((state) => state.activeSessionId);
  const messages = useChatStore((state) => state.messagesBySession[sessionId ?? ''] ?? NO_MESSAGES);
  const handleReferences = useHandleReferences();
  const versions = useSessionVersions();
  const boardNodes = useCanvasStore((state) => state.nodesBySession[sessionId ?? '']);
  const selectedNodeIds = useCanvasStore((state) => state.selectedNodeIds);
  const { groups: threeViews } = useThreeViews();
  const { artboard } = useCanvasArtboard(sessionId);
  // Export board depends on the artboard having something visible inside it, not on a generated version.
  const boardHasContent = boardNodes !== undefined && artboardContent(boardNodes, artboard).length > 0;
  // Without a version the board has no picture of its own to cut out: 去背景 acts on the one picture layer selected on it.
  const boardPicture = selectedImageLayer(boardNodes, selectedNodeIds);
  // The version's own layer; the person may have deleted it while other layers stay (#278).
  const objectLayer = currentObjectLayer(boardNodes, object, sessionId, proxyAssetUrl);
  // #681: a click selects a picture without putting it on the board, so the picture on the stage may not be on the
  // board at all. The board actions would then act on other content: they stay off and say how to put it there,
  // unless a picture is selected on the board (#705).
  const offBoard = stagePictureOffBoard(object, boardNodes, objectLayer, boardPicture);
  const offBoardReason = schemaText(schema, 'ui.studio.stage.action.not_on_board');
  const showProcess = useStudioStore((state) => state.showProcess);
  const processing = useModelProcessingCapabilities().available;
  const requestImageCommand = useStudioStore((state) => state.requestImageCommand);
  const requestContinue = useStudioStore((state) => state.requestContinue);
  const comparing = useStudioStore((state) => state.compare !== null);
  const endCompare = useStudioStore((state) => state.endCompare);
  const { openStageLightbox, startCompare } = useStageViewer();

  const text = (key: string) => schemaText(schema, key);
  const tile = object ? tileOfObject(versions, object) : null;
  const older = object !== null && isOlderVersion(versions.tiles, tile?.key ?? null);
  const label = object ? versionLabel(schema, tile, object.kind) : text('ui.studio.stage.board');
  const group = tile && tile.views.length > 0 ? threeViews.find((item) => `g:${item.runId}` === tile.key) ?? null : null;
  // The 3D pick when it is a multiview model (#65); only then does 转 3D use the group's views.
  const multiviewPick = (() => {
    const model = pickMultiviewModel(modelOfferings, pickedModel ?? undefined);
    return model && model.modelId === pickedModel ? model : null;
  })();
  // #1392: Rodin also takes one picture, so while its group has too few views 转 3D still converts the front alone.
  const multiviewGroup = multiviewPick !== null && group !== null
    && !(multiviewPick.mode === 'marked' && !groupMultiview(group, multiviewPick).ready);
  // Otherwise a three-view group makes a 3D model from its front view only, whichever view is on the stage.
  // A front view the person replaced with an upload has no Task (#65): its input asset is converted instead.
  const replacedFront = group && group.modelSource.available && !group.modelSource.taskId
    ? schema.runtime.http.routes.asset_item.replace('{assetID}', encodeURIComponent(group.modelSource.assetId))
    : '';
  const frontObject: CurrentObject | null = group && group.modelSource.available && group.modelSource.taskId && sessionId
    ? (() => {
      const url = proxyAssetUrl(taskAssetRoute(schema, group.modelSource.taskId, group.modelSource.assetId), group.modelSource.taskId);
      return url ? { taskId: group.modelSource.taskId, kind: 'image' as const, url, assetId: group.modelSource.assetId, imageUrls: [url], sessionId } : null;
    })()
    : null;
  // #736: only the stage's 转 3D still converts the board, while the dashed frame holds this picture's layer (#610),
  // the same rule toThreeD applies at click time; the button then says 将转画板 beside it. The conversation's 转 3D
  // always converts the picture alone.
  const threeDObject = frontObject ?? object;
  const threeDConvertsBoard = !replacedFront
    && boardConvertedTo3D(threeDObject, () => boardNodes ?? [], proxyAssetUrl) !== null;
  // Merging stamps everything visible in the dashed frame (free, no model). With a picture on the stage it
  // applies whenever the frame holds more than that picture's own untouched pixels (a second picture, a drawing,
  // a crop, a hand-painted change); with only the board (no version yet) whenever the frame holds anything.
  const mergeable = object === null
    ? boardHasContent
    : object.kind === 'image' && boardNodes !== undefined && artboard !== null
      && artboardDiffersFromObject(boardNodes, artboard, object, (url) => proxyAssetUrl(url, object.taskId) ?? url);

  // One entry per action id the code can handle (the type makes a missing id a compile error). null: not
  // offered in the current state. The Schema's stage_actions decide which of these are drawn, and where.
  const bindings: Record<StageActionId, ActionBinding | null> = {
    merge: offBoard ? { run: () => undefined, variant: 'outline', disabled: true, reason: offBoardReason }
      : mergeable ? { run: () => requestImageCommand('merge-version'), variant: 'outline' } : null,
    continue_from: object && older
      ? {
        run: () => {
          requestContinue();
          toast.success(formatSchemaText(text('ui.studio.continue.armed'), { label }));
        },
        variant: 'outline',
      }
      : null,
    // Inpainting repaints the artboard's content (the mask belongs to the canvas, see inpaintEntry): it is off only
    // while the dashed frame holds nothing, also when the version's own layer was deleted and nothing else is left.
    inpaint: object
      ? {
        run: () => requestImageCommand('inpaint'),
        disabled: offBoard || !boardHasContent,
        reason: offBoard ? offBoardReason : text('ui.studio.stage.action.inpaint_board_empty'),
      }
      : null,
    // With a picture on the stage it acts on the selected layer, else on that picture (the workspace board decides, see
    // removeBackgroundTarget); once that picture's layer is deleted, only a selected picture layer is left to act on.
    // On a board without a version it needs exactly one picture layer selected. #681: a picture layer the person
    // selected on the board is explicit; without one, a picture that is not on the board says how to put it there.
    remove_background: object
      ? {
        run: () => requestImageCommand('remove-background'),
        disabled: boardPicture === null && objectLayer === undefined,
        reason: offBoard ? offBoardReason : text('ui.studio.stage.action.remove_background_no_layer'),
      }
      : {
        run: () => requestImageCommand('remove-background'),
        disabled: boardPicture === null,
        reason: text('ui.studio.stage.action.remove_background_board_reason'),
        target: text('ui.studio.stage.action.remove_background_board_target'),
      },
    to_3d: object
      ? multiviewPick && group && multiviewGroup
        ? {
          // #65: the 3D model picked takes several views (its Schema declaration), so a group on the stage is
          // made into one model from its finished views, as the card's 用三视图生成 3D does.
          run: () => multiviewToThreeD(group, multiviewPick),
          disabled: !groupMultiview(group, multiviewPick).ready,
          reason: text(`ui.studio.three_view.${multiviewWaitKey(multiviewPick, groupMultiview(group, multiviewPick).slots,
            (key) => text(`ui.studio.three_view.${key}`) !== '')}`),
        }
        : {
          run: () => (replacedFront ? inputPictureToThreeD(replacedFront) : toThreeD(frontObject ?? object)),
          disabled: group !== null && frontObject === null && replacedFront === '',
          reason: text('ui.studio.three_view.to_3d_wait'),
          ...(threeDConvertsBoard
            ? { target: text('ui.studio.stage.action.to_3d_board_target'), note: text('ui.studio.stage.action.to_3d_board_note') }
            : group?.modelSource.note ? { target: group.modelSource.note } : {}),
        }
      : null,
    retexture_with_image: object ? { render: (view) => <RetextureWithImageAction object={object} view={view} /> } : null,
    capture_2d: object
      ? { run: () => captureToTwoD(object), disabled: !object.assetId || captureBlock !== null, reason: text(captureBlock ?? CAPTURE_BLOCK_TEXT.notReady) }
      : null,
    // 导入模型 (#950): one step from a file to a model on the stage, offered whatever is on the stage (an empty
    // board, a picture, a model) when the Schema declares an import. Free, so there is no cost line to explain.
    import_model: modelImportProfile(schema) ? { render: (view) => <StageImportModelAction view={view} /> } : null,
    // 发送到对话 makes the next message a canvas turn (#644): with a picture on the stage it is always offered, but
    // #677: greyed with its reason while there is no dashed frame or nothing in it, so a press never does nothing.
    send_chat: object || boardHasContent
      ? {
        run: () => requestImageCommand('send-board'),
        disabled: !boardHasContent,
        reason: text('ui.studio.stage.action.send_chat_empty'),
      }
      : null,
    export_board: {
      run: () => requestImageCommand('export-board'),
      disabled: offBoard || !boardHasContent,
      reason: offBoard ? offBoardReason : text('ui.studio.stage.action.export_board_empty'),
    },
    // Pictures and models both compare (models turn side by side); only a picture has a large view.
    compare: object ? { run: () => (comparing ? endCompare() : startCompare()), pressed: comparing } : null,
    enlarge: object ? { run: () => openStageLightbox() } : null,
  };

  const kind = stageKindOf(object);
  const actionGroups = STAGE_ACTION_GROUPS.map((name) => {
    const nodes: ReactNode[] = [];
    // Only the produce group carries labels; output and view stay icon-only so the toolbar never crowds.
    const iconOnly = name !== 'produce';
    for (const view of stageActionViews(schema, kind, name)) {
      const binding = bindings[view.id];
      if (!binding) continue;
      if ('render' in binding) {
        nodes.push(<Fragment key={view.id}>{binding.render(view)}</Fragment>);
        continue;
      }
      nodes.push(
        <ActionButton
          key={view.id}
          view={binding.target ? withTarget(schema, view, binding.target) : view}
          iconOnly={iconOnly}
          variant={binding.variant}
          disabled={binding.disabled}
          disabledReason={binding.reason}
          pressed={binding.pressed}
          onAct={binding.run}
        />,
      );
      if (binding.note) {
        nodes.push(<span key={`${view.id}-note`} className="shrink-0 whitespace-nowrap text-[11px] text-muted-foreground" data-testid={`${view.testId}-note`}>{binding.note}</span>);
      }
    }
    if (name === schema.canvas.frontend.processing_action.group && kind === 'model') {
      // 3D processing steps are not in the Schema table: one per available processing capability.
      for (const capability of processing) {
        nodes.push(<ActionButton key={`process-${capability.id}`} view={processStepView(schema, capability)} iconOnly={iconOnly} onAct={() => showProcess(capability.id)} />);
      }
    }
    return { name, nodes };
  }).filter((entry) => entry.nodes.length > 0);

  const actions = (
    // The identity group keeps its kind badge and version; the actions take the rest of the header and page
    // sideways with arrow buttons when they do not fit, so nothing paints over the right panel (#274).
    <StageActionStrip previousLabel={text('ui.studio.stage.actions_previous')} nextLabel={text('ui.studio.stage.actions_next')}>
      {actionGroups.map((entry, index) => (
        <Fragment key={entry.name}>
          {index > 0 ? <span aria-hidden className="mx-2 h-5 w-px shrink-0 bg-border" data-testid="stage-group-rule" /> : null}
          <div role="group" aria-label={text(`ui.studio.stage.group.${entry.name}`)} data-group={entry.name} className="flex shrink-0 items-center gap-1">{entry.nodes}</div>
        </Fragment>
      ))}
    </StageActionStrip>
  );

  if (!object) {
    return (
      <header className="@container flex h-11 shrink-0 items-center gap-3 border-b border-border px-3" data-testid="stage-header" data-kind="board">
        <div className="flex min-w-0 max-w-[45%] shrink-0 items-center gap-2 overflow-hidden" role="group" aria-label={text('ui.studio.stage.group.identity')}>
          <KindBadge kind="image" />
          <h2 className="shrink-0 text-sm font-semibold" data-testid="stage-board-title">{label}</h2>
        </div>
        {actions}
      </header>
    );
  }

  const handle = object.handle ?? handleOfObject(messages, object);
  // The handle is a tag that writes it into the next message (a picture is attached as well).
  const handleReference = handle ? objectReference(object, handle, handleReferences) : null;
  const parent = tile ? primaryParent(tile) : null;
  const parentTile = parent?.known ? versions.tiles.find((item) => item.key === parent.key) ?? null : null;
  const parentObject = parentTile && sessionId ? objectOfTile(parentTile, sessionId) : null;
  const sourceUnknown = Boolean(tile && !parentTile && tile.parents.some((item) => !item.known));

  return (
    <header className="@container flex h-11 shrink-0 items-center gap-3 border-b border-border px-3" data-testid="stage-header" data-kind={object.kind}>
      <div className="flex min-w-0 max-w-[45%] shrink-0 items-center gap-2 overflow-hidden" role="group" aria-label={text('ui.studio.stage.group.identity')}>
        <KindBadge kind={object.kind} />
        <h2 className="shrink-0 text-sm font-semibold" data-testid="stage-version">{label}</h2>
        {handle && handleReference ? (
          <HandleTag reference={handleReference} testId="stage-handle" wrapperClassName="min-w-0" className="min-w-0 truncate bg-muted px-1.5 py-0.5 font-mono text-[11px] leading-normal text-muted-foreground hover:text-foreground" />
        ) : handle ? (
          <span className="min-w-0 truncate rounded-sm bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground" data-testid="stage-handle">{handle}</span>
        ) : null}
        {older ? (
          <HintTooltip name={text('ui.studio.stage.older_version')} hint={text('ui.studio.stage.action.continue_from_hint')} className="shrink-0">
            <span className="shrink-0 rounded-sm bg-warning/15 px-1.5 py-0.5 text-[11px] text-warning" data-testid="stage-older">{text('ui.studio.stage.older_version')}</span>
          </HintTooltip>
        ) : null}
        {parentTile && parentObject ? (
          <HintTooltip
            name={text('ui.studio.stage.source_open')}
            hint={formatSchemaText(text('ui.studio.stage.source_from'), { label: versionLabel(schema, parentTile, parentTile.domain) })}
            className="min-w-0"
          >
            <button
              type="button"
              onClick={() => viewOnStage(parentObject)}
              aria-label={text('ui.studio.stage.source_open')}
              data-testid="stage-source"
              className="flex min-w-0 items-center gap-1 rounded-sm text-xs text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
            >
              <Link2 aria-hidden className="size-3 shrink-0" />
              <span className="hidden truncate @4xl:inline">{formatSchemaText(text('ui.studio.stage.source_from'), { label: versionLabel(schema, parentTile, parentTile.domain) })}</span>
            </button>
          </HintTooltip>
        ) : sourceUnknown ? (
          <HintTooltip name={text('ui.studio.stage.source_unknown')} className="min-w-0">
            <span className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground" data-testid="stage-source-unknown">
              <Link2 aria-hidden className="size-3 shrink-0" />
              <span className="hidden truncate @4xl:inline">{text('ui.studio.stage.source_unknown')}</span>
            </span>
          </HintTooltip>
        ) : null}
      </div>
      {actions}
    </header>
  );
}
