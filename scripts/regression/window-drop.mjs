// #954 全窗口拖拽接管回归（dev-test，fake 上游，零费用；Chromium 与 WebKit 各一轮，1440×900）。
//
// 期望（每个引擎）：
//   LAYER   外部文件拖进窗口：任何位置的 dragover 都被接管（defaultPrevented），出现覆盖全窗口的提示层；
//           指针在对话一侧时对话区为强调态、画板区为待命态，移到右侧（含顶栏右半）后互换；
//           应用内拖动（只带 text/plain）不出现提示层；离开窗口（边缘 dragleave）与 Esc 后提示层消失。
//   CHAT    图片落在消息列表空白处：成为输入区附件，页面没有跳转（beforeunload 未触发）。
//   BOARD   图片落在右侧栏、顶栏右半：放入画板（各图层数 +1）。
//   IMPORT  #955：提示层对所有文件拖拽写出“3D 模型松开即导入”；.glb 落在画板侧（画板已挂载）、输入区（3D 模式，画板未挂载）、
//           消息列表空白处（与图片混合）都被接管、导入成功并在舞台打开，不出现图片校验报错；带骨骼与动画的 .glb 同样导入成功，
//           提示“已忽略骨骼与动画”；两个 .glb 依次导入（第二个在第一个结束后才开始），最后一个成功的成为当前对象；
//           .fbx/.usdz 与超出体积上限的文件给出写明支持格式与上限的文案，不发起上传；内容不合法的 .glb 给出失败文案，
//           再拖一个合法文件一步继续。
//   INTERNAL #1027：页面内 <img> 的拖动（dragstart 发生在页面里；Chromium 对它也会列出 Files，用例里以带 Files 的 DataTransfer 等价构造）
//           拖到画板与输入区上：dragover/drop 都不被接管（不 preventDefault）、不出现提示层、画板图层数与附件数不变、不出提示；
//           dragend 后的下一次外部文件拖入照常被接管（提示层出现，图片放入画板）；连续多次页面内拖动各自独立。
//           #1054：拖动进行中源元素被替换（离开文档）时，该次拖动余下的 dragover/drop 仍不被接管、不放入画板；drop 后、或无 dragend 与 drop 且静默超过 1 秒后，外部文件拖入照常被接管；
//           源离开文档后出现数据类型与该次拖动不同的 dragover（另一次拖动），静默窗口内也立即被接管。
//           #1204：用鼠标真实拖动页面内 <img>（trusted 事件），源在第一次 dragover 之前离开文档，拖动在窗口外松开（没有 dragend 与 mousemove），
//           1 秒内再拖入外部文件并持续 1.5 秒：每一次 dragover 都被接管、出现提示层。Chromium 的外部文件由 CDP 派发（trusted）；
//           WebKit 没有对应接口，外部文件仍用页面内构造的 DragEvent。
//   EDITOR  #1027：输入区的展开编辑框（门户，盖在画板区上方）声明拖放意图：外部文件拖到它上面，提示层写“松开加入附件”而不是“放入画板”，松开后文件成为附件。
// 除 #1204 用例外，拖放事件由页面内构造的 DataTransfer 与 DragEvent 派发（Playwright 无法发起真实的操作系统拖拽），
// 所以它核对的是接管、分发与提示层的逻辑，不替代人工在真实浏览器里拖一次文件的验收。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/window-drop.mjs
// 环境变量：ENGINES=chromium,webkit（默认两个）；OUT；PLAYWRIGHT_MODULE_PATH。
// 造数：Agent 专用账号下标题带 rg-<时间戳> 的 1 个会话；不提交任何生成。目标不是 fake 形态时退出码 2。
// 最后一行 `=== window-drop: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import fs from 'node:fs';
import path from 'node:path';
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

// 最小的静态 GLB（一个四边形）与带骨骼和动画的 GLB（Mixamo 形：Armature 缩放 0.01、两个关节、一段动画），
// 由 internal/assets/modelimport 的测试夹具（plainQuad、skinnedFigure）导出，保证过导入校验；拖放用例借它们走真实导入。
const PLAIN_GLB = 'Z2xURgIAAAD0AgAAbAIAAEpTT057ImFjY2Vzc29ycyI6W3siYnVmZmVyVmlldyI6MCwiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsIm1heCI6WzEsMSwwXSwibWluIjpbMCwwLDBdLCJ0eXBlIjoiVkVDMyJ9LHsiYnVmZmVyVmlldyI6MSwiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsInR5cGUiOiJWRUMzIn0seyJidWZmZXJWaWV3IjoyLCJjb21wb25lbnRUeXBlIjo1MTIzLCJjb3VudCI6NiwidHlwZSI6IlNDQUxBUiJ9XSwiYXNzZXQiOnsidmVyc2lvbiI6IjIuMCJ9LCJidWZmZXJWaWV3cyI6W3siYnVmZmVyIjowLCJieXRlTGVuZ3RoIjo0OCwiYnl0ZU9mZnNldCI6MCwidGFyZ2V0IjozNDk2Mn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjQ4LCJieXRlT2Zmc2V0Ijo0OCwidGFyZ2V0IjozNDk2Mn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjEyLCJieXRlT2Zmc2V0Ijo5NiwidGFyZ2V0IjozNDk2M31dLCJidWZmZXJzIjpbeyJieXRlTGVuZ3RoIjoxMDh9XSwibWVzaGVzIjpbeyJwcmltaXRpdmVzIjpbeyJhdHRyaWJ1dGVzIjp7Ik5PUk1BTCI6MSwiUE9TSVRJT04iOjB9LCJpbmRpY2VzIjoyfV19XSwibm9kZXMiOlt7Im1lc2giOjB9XSwic2NlbmUiOjAsInNjZW5lcyI6W3sibm9kZXMiOlswXX1dfWwAAABCSU4AAAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAgD8AAAAAAAAAAAAAgD8AAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAIA/AAAAAAAAAAAAAIA/AAAAAAAAAAAAAIA/AAABAAIAAAACAAMA';
const RIGGED_GLB = 'Z2xURgIAAACwBwAAMAYAAEpTT057ImFjY2Vzc29ycyI6W3siYnVmZmVyVmlldyI6MCwiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsIm1heCI6WzUwLDE3MCwwXSwibWluIjpbLTUwLDAsMF0sInR5cGUiOiJWRUMzIn0seyJidWZmZXJWaWV3IjoxLCJjb21wb25lbnRUeXBlIjo1MTI2LCJjb3VudCI6NCwidHlwZSI6IlZFQzMifSx7ImJ1ZmZlclZpZXciOjIsImNvbXBvbmVudFR5cGUiOjUxMjEsImNvdW50Ijo0LCJ0eXBlIjoiVkVDNCJ9LHsiYnVmZmVyVmlldyI6MywiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsInR5cGUiOiJWRUM0In0seyJidWZmZXJWaWV3Ijo0LCJjb21wb25lbnRUeXBlIjo1MTI2LCJjb3VudCI6MiwidHlwZSI6Ik1BVDQifSx7ImJ1ZmZlclZpZXciOjUsImNvbXBvbmVudFR5cGUiOjUxMjYsImNvdW50IjoyLCJtYXgiOlsxXSwibWluIjpbMF0sInR5cGUiOiJTQ0FMQVIifSx7ImJ1ZmZlclZpZXciOjYsImNvbXBvbmVudFR5cGUiOjUxMjYsImNvdW50IjoyLCJ0eXBlIjoiVkVDNCJ9LHsiYnVmZmVyVmlldyI6NywiY29tcG9uZW50VHlwZSI6NTEyMywiY291bnQiOjYsInR5cGUiOiJTQ0FMQVIifV0sImFuaW1hdGlvbnMiOlt7ImNoYW5uZWxzIjpbeyJzYW1wbGVyIjowLCJ0YXJnZXQiOnsibm9kZSI6MiwicGF0aCI6InJvdGF0aW9uIn19XSwic2FtcGxlcnMiOlt7ImlucHV0Ijo1LCJvdXRwdXQiOjZ9XX1dLCJhc3NldCI6eyJ2ZXJzaW9uIjoiMi4wIn0sImJ1ZmZlclZpZXdzIjpbeyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjQ4LCJieXRlT2Zmc2V0IjowLCJ0YXJnZXQiOjM0OTYyfSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6NDgsImJ5dGVPZmZzZXQiOjQ4LCJ0YXJnZXQiOjM0OTYyfSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6MTYsImJ5dGVPZmZzZXQiOjk2LCJ0YXJnZXQiOjM0OTYyfSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6NjQsImJ5dGVPZmZzZXQiOjExMiwidGFyZ2V0IjozNDk2Mn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjEyOCwiYnl0ZU9mZnNldCI6MTc2fSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6OCwiYnl0ZU9mZnNldCI6MzA0fSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6MzIsImJ5dGVPZmZzZXQiOjMxMn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjEyLCJieXRlT2Zmc2V0IjozNDQsInRhcmdldCI6MzQ5NjN9XSwiYnVmZmVycyI6W3siYnl0ZUxlbmd0aCI6MzU2fV0sIm1lc2hlcyI6W3sicHJpbWl0aXZlcyI6W3siYXR0cmlidXRlcyI6eyJKT0lOVFNfMCI6MiwiTk9STUFMIjoxLCJQT1NJVElPTiI6MCwiV0VJR0hUU18wIjozfSwiaW5kaWNlcyI6N31dfV0sIm5vZGVzIjpbeyJjaGlsZHJlbiI6WzFdLCJuYW1lIjoiQXJtYXR1cmUiLCJzY2FsZSI6WzAuMDEsMC4wMSwwLjAxXX0seyJjaGlsZHJlbiI6WzJdLCJuYW1lIjoiSGlwcyJ9LHsibmFtZSI6IkhlYWQiLCJ0cmFuc2xhdGlvbiI6WzAsMTAwLDBdfSx7Im1lc2giOjAsIm5hbWUiOiJCb2R5Iiwic2tpbiI6MH1dLCJzY2VuZSI6MCwic2NlbmVzIjpbeyJub2RlcyI6WzAsM119XSwic2tpbnMiOlt7ImludmVyc2VCaW5kTWF0cmljZXMiOjQsImpvaW50cyI6WzEsMl0sInNrZWxldG9uIjoxfV19ICBkAQAAQklOAAAASMIAAAAAAAAAAAAASEIAAAAAAAAAAAAASEIAACpDAAAAAAAASMIAACpDAAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAAAAAAAAAAQAAAAEAAAAAAIA/AAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAgD8AAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAAAAAAAAAAAAgD8AAAAAAAAAAAAAAAAAAAAAAACAPwAAgD8AAAAAAAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAMjCAAAAAAAAgD8AAAAAAACAPwAAAAAAAAAAAAAAAAAAgD8AAAAAAAAAAPQENT/0BDU/AAABAAIAAAACAAMA';

requireFake();
const ENGINES = (process.env.ENGINES || 'chromium,webkit').split(',').map((item) => item.trim()).filter(Boolean);
const dir = outDir('window-drop');
const { rec, finish } = reporter('window-drop');

async function run(engine) {
  const browser = await launch(engine);
  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  const h = helpers(ctx, page, dir);
  const [, session] = await h.api('POST', '/api/chat/sessions', { title: `${tag} window-drop-${engine}` });
  await h.openSession(session.id);
  await page.evaluate(() => { window.__navigations = 0; window.addEventListener('beforeunload', () => { window.__navigations += 1; }); });

  const transfer = (kinds, sizes = {}) => page.evaluateHandle(async ([kinds, sizes, plain, rigged]) => {
    const bytes = (base64) => Uint8Array.from(atob(base64), (char) => char.charCodeAt(0));
    const dt = new DataTransfer();
    for (const [kind, color] of [['png', '#3366cc'], ['png2', '#cc6633'], ['png3', '#33cc66']]) {
      if (!kinds.includes(kind)) continue;
      const canvas = document.createElement('canvas'); canvas.width = 64; canvas.height = 48;
      const context = canvas.getContext('2d'); context.fillStyle = color; context.fillRect(0, 0, 64, 48);
      const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/png'));
      dt.items.add(new File([blob], `${kind}.png`, { type: 'image/png' }));
    }
    if (kinds.includes('glb')) dt.items.add(new File([bytes(plain)], 'model.glb', { type: '' }));
    if (kinds.includes('rigged')) dt.items.add(new File([bytes(rigged)], 'rigged.glb', { type: 'model/gltf-binary' }));
    if (kinds.includes('badglb')) dt.items.add(new File(['glTF'], 'broken.glb', { type: '' }));
    if (kinds.includes('3mf')) dt.items.add(new File(['x'], 'part.3mf', { type: '' }));
    if (kinds.includes('usdz')) dt.items.add(new File(['x'], 'toy.usdz', { type: 'model/vnd.usdz+zip' }));
    if (kinds.includes('huge')) {
      // Over the ceiling without allocating it: the page reads `size` (the upload is never reached).
      const huge = new File(['x'], 'huge.glb', { type: '' });
      Object.defineProperty(huge, 'size', { value: sizes.limit + 1 });
      dt.items.add(huge);
    }
    if (kinds.includes('text')) dt.setData('text/plain', 'layer');
    return dt;
  }, [kinds, sizes, PLAIN_GLB, RIGGED_GLB]);
  const fire = (type, x, y, dt) => page.evaluate(([type, x, y, dt]) => {
    const event = new DragEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, dataTransfer: dt });
    (document.elementFromPoint(x, y) || document.body).dispatchEvent(event);
    return event.defaultPrevented;
  }, [type, x, y, dt]);
  const state = (zone) => h.tid(`window-drop-zone-${zone}`).getAttribute('data-state').catch(() => null);
  const layerShown = async () => (await h.tid('window-drop-layer').count()) > 0;
  const layers = () => page.locator('[data-testid="canvas-layers-list"] li').count();
  const toasts = () => page.locator('[data-sonner-toast]').allInnerTexts();
  const label = (text) => `${engine}: ${text}`;

  // LAYER
  const files = await transfer(['png']);
  const taken = await fire('dragover', 100, 400, files);
  rec(taken && await layerShown(), label('LAYER 外部文件 dragover 被接管并出现提示层'));
  rec(await state('chat') === 'active' && await state('board') === 'standby', label('LAYER 指针在对话侧：对话强调、画板待命'));
  const modelHints = [await h.tid('window-drop-model-hint-chat').innerText().catch(() => ''), await h.tid('window-drop-model-hint-board').innerText().catch(() => '')];
  rec(modelHints.every((line) => line.includes('3D')), label('LAYER 两块都写出 3D 模型松开即导入（拖动时拿不到文件名，对所有文件拖拽都写）'), modelHints.join(' | '));
  await fire('dragover', 1000, 20, files);
  rec(await state('board') === 'active' && await state('chat') === 'standby', label('LAYER 指针移到顶栏右半：画板强调、对话待命'));
  await h.shot(`window-drop-${engine}`);
  await page.keyboard.press('Escape');
  rec(!(await layerShown()), label('LAYER Esc 后提示层消失'));
  await fire('dragover', 100, 400, files);
  await fire('dragleave', 0, 0, await transfer(['png']));
  rec(!(await layerShown()), label('LAYER 拖出窗口边缘后提示层消失'));
  const text = await transfer(['text']);
  const inApp = await fire('dragover', 100, 400, text);
  rec(!inApp && !(await layerShown()), label('LAYER 应用内的文字拖动不触发提示层、不被接管'));

  // CHAT
  const attachedBefore = await h.tid('composer-attachment-chip').count();
  rec(await fire('drop', 200, 300, await transfer(['png'])), label('CHAT 图片落在消息列表空白处被接管'));
  await sleep(1500);
  rec(await h.tid('composer-attachment-chip').count() === attachedBefore + 1, label('CHAT 成为输入区附件'));

  // BOARD
  const before = await layers();
  await fire('drop', 1250, 400, await transfer(['png']));
  await sleep(2500);
  rec(await layers() === before + 1, label('BOARD 图片落在右侧栏：放入画板'));
  await fire('drop', 1000, 20, await transfer(['png']));
  await sleep(2500);
  rec(await layers() === before + 2, label('BOARD 图片落在顶栏右半：放入画板'));
  // INTERNAL #1027 页面内 <img> 拖动：不被画板与输入区当作外部文件
  // A plain <img> of the page with no drag handler of its own (an attachment chip is a card drag source, and its handler
  // needs the DataTransfer a synthetic dragstart does not carry).
  const pageDrag = (type) => page.evaluate((type) => {
    document.querySelector('img[data-rg-internal]').dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true }));
  }, type);
  await page.evaluate(() => {
    const image = document.createElement('img'); image.setAttribute('data-rg-internal', '1'); image.alt = ''; image.src = 'data:image/gif;base64,R0lGODlhAQABAAAAACw='; document.body.appendChild(image);
  });
  const boardPoint = [900, 400];
  const composerBox = await h.tid('studio-composer').boundingBox();
  const composerPoint = [Math.round(composerBox.x + composerBox.width / 2), Math.round(composerBox.y + composerBox.height / 2)];
  const chipsNow = () => h.tid('composer-attachment-chip').count();
  const internalLayers = await layers();
  const internalChips = await chipsNow();
  const toastsBefore = (await toasts()).length;
  // Each page drag is a whole drag (dragstart, dragover, drop, dragend), as in a browser; three in a row, each target in turn.
  for (const round of [1, 2, 3]) {
    for (const [name, point] of [['画板', boardPoint], ['输入区', composerPoint]]) {
      await pageDrag('dragstart');
      const over = await fire('dragover', ...point, await transfer(['png']));
      const layerDuringDrag = await layerShown();
      const dropped = await fire('drop', ...point, await transfer(['png']));
      await pageDrag('dragend');
      await sleep(600);
      rec(!over && !dropped && !layerDuringDrag, label(`INTERNAL 第 ${round} 次：页面内图片拖到${name}，dragover 与 drop 都不被接管、不出现提示层`), JSON.stringify({ over, dropped, layerDuringDrag }));
      rec(await layers() === internalLayers && await chipsNow() === internalChips && (await toasts()).length === toastsBefore, label(`INTERNAL 第 ${round} 次：落在${name}后图层数、附件数不变，也没有提示`));
    }
    const outside = await fire('dragover', ...boardPoint, await transfer(['png']));
    rec(outside && await layerShown(), label(`INTERNAL 第 ${round} 次：dragend 后外部文件拖入照常被接管并出现提示层`));
    await page.keyboard.press('Escape');
  }
  // #1054 The drag source is replaced under a running drag (a list re-rendered by a stream): the rest of that drag is still
  // the page's own, so dragover and drop are not taken and nothing is put on the board.
  await pageDrag('dragstart');
  await page.evaluate(() => { document.querySelectorAll('img[data-rg-internal]').forEach((image) => image.remove()); });
  const replacedOver = await fire('dragover', ...boardPoint, await transfer(['png']));
  const replacedLayer = await layerShown();
  const replacedDropped = await fire('drop', ...boardPoint, await transfer(['png']));
  await sleep(600);
  rec(!replacedOver && !replacedLayer && !replacedDropped, label('INTERNAL 拖动中源元素被替换：dragover 与 drop 仍不被接管、不出现提示层'), JSON.stringify({ replacedOver, replacedLayer, replacedDropped }));
  rec(await layers() === internalLayers, label('INTERNAL 拖动中源元素被替换：落在画板后图层数不变'));
  // The drop ended that drag: the next outside file is taken at once. And a drag that never ended (no dragend, no drop,
  // source gone) stops blocking after its quiet window (1 s without a dragover).
  rec(await fire('dragover', ...boardPoint, await transfer(['png'])), label('INTERNAL 被替换的拖动 drop 之后：下一次外部文件拖入立即被接管'));
  await page.keyboard.press('Escape');
  await page.evaluate(() => {
    const image = document.createElement('img'); image.setAttribute('data-rg-internal', '1'); image.alt = ''; image.src = 'data:image/gif;base64,R0lGODlhAQABAAAAACw='; document.body.appendChild(image);
  });
  await pageDrag('dragstart');
  await page.evaluate(() => { document.querySelectorAll('img[data-rg-internal]').forEach((image) => image.remove()); });
  await sleep(1500);
  rec(await fire('dragover', ...boardPoint, await transfer(['png'])), label('INTERNAL 拖动源离开文档且没有 dragend 与 drop：静默超时后下一次外部文件拖入仍被接管'));
  await page.keyboard.press('Escape');
  // The page drag shows its types while its source is in the document; once the source left, a dragover with other
  // types is another drag (its end was never seen, no mouse move here), taken at once within the quiet window.
  await page.evaluate(() => {
    const image = document.createElement('img'); image.setAttribute('data-rg-internal', '1'); image.alt = ''; image.src = 'data:image/gif;base64,R0lGODlhAQABAAAAACw='; document.body.appendChild(image);
  });
  await pageDrag('dragstart');
  const typedOver = await fire('dragover', ...boardPoint, await transfer(['png', 'text']));
  await page.evaluate(() => { document.querySelectorAll('img[data-rg-internal]').forEach((image) => image.remove()); });
  const otherTaken = await fire('dragover', ...boardPoint, await transfer(['png']));
  rec(!typedOver && otherTaken, label('INTERNAL 拖动源离开文档后类型不同的 dragover：视为另一次拖动，静默窗口内也立即被接管'), JSON.stringify({ typedOver, otherTaken }));
  await page.keyboard.press('Escape');
  // #1204 A real mouse drag of a page <img> whose source leaves the document before the first dragover (removed on the
  // dragenter that precedes it) and that is released outside the window: no dragend, no mousemove. An outside file dragged
  // in right after is taken at every dragover; its own dragovers must not keep the ended page drag alive.
  const pixel = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';
  await page.evaluate(async (pixel) => {
    const image = document.createElement('img'); image.setAttribute('data-rg-internal', '1'); image.alt = ''; image.src = `data:image/png;base64,${pixel}`;
    image.style.cssText = 'position:fixed;left:600px;top:300px;width:100px;height:100px;z-index:2147483647';
    document.body.appendChild(image);
    await image.decode(); // An image that is not loaded yet starts no image drag.
    const seen = []; window.__pageDragLog = seen;
    const note = (event) => {
      const entry = { type: event.type, trusted: event.isTrusted, types: [...(event.dataTransfer?.types ?? [])], at: performance.now() };
      seen.push(entry);
      setTimeout(() => { entry.taken = event.defaultPrevented; }, 0);
      if (event.type === 'dragenter' && image.isConnected) { image.remove(); seen.push({ type: 'removed', at: performance.now() }); }
    };
    const names = ['dragstart', 'dragenter', 'dragover', 'dragend', 'drop', 'mousemove'];
    names.forEach((name) => window.addEventListener(name, note, true));
    window.__stopPageDragLog = () => names.forEach((name) => window.removeEventListener(name, note, true));
  }, pixel);
  await sleep(300);
  await page.mouse.move(650, 350);
  await page.mouse.down();
  await page.mouse.move(665, 365, { steps: 2 });
  await page.mouse.move(800, 400, { steps: 3 });
  await page.mouse.move(-50, -50, { steps: 2 });
  await page.mouse.up();
  await page.evaluate(() => { window.__pageDragLog.push({ type: 'released', at: performance.now() }); });
  const outsideFile = path.join(dir, 'outside.png');
  fs.writeFileSync(outsideFile, Buffer.from(pixel, 'base64'));
  const cdp = engine === 'chromium' ? await ctx.newCDPSession(page) : null;
  const outsideData = cdp ? { items: [], files: [outsideFile], dragOperationsMask: 1 } : await transfer(['png']);
  const outsideOver = (type) => (cdp
    ? cdp.send('Input.dispatchDragEvent', { type: type === 'dragenter' ? 'dragEnter' : 'dragOver', x: boardPoint[0], y: boardPoint[1], data: outsideData })
    : fire(type, ...boardPoint, outsideData));
  await outsideOver('dragenter');
  for (let step = 0; step < 6; step += 1) { await outsideOver('dragover'); await sleep(250); }
  const layerForOutside = await layerShown();
  const dragLog = await page.evaluate(() => { window.__stopPageDragLog(); return window.__pageDragLog; });
  if (cdp) { await cdp.send('Input.dispatchDragEvent', { type: 'dragCancel', x: 0, y: 0, data: outsideData }); await cdp.detach(); }
  await page.keyboard.press('Escape');
  const at = (type) => dragLog.findIndex((entry) => entry.type === type);
  const released = at('released');
  const outsideOvers = dragLog.slice(released + 1).filter((entry) => entry.type === 'dragover');
  const gap = outsideOvers.length ? Math.round(outsideOvers[0].at - dragLog[released - 1].at) : -1;
  // The case only means something when the browser really went through it, so its conditions are checked, not assumed.
  rec(at('dragstart') >= 0 && dragLog[at('dragstart')].trusted && at('removed') > at('dragstart') && at('removed') < at('dragover') && at('dragover') < released
    && !dragLog.some((entry, index) => index > at('removed') && ['dragend', 'drop', 'mousemove'].includes(entry.type)) && gap >= 0 && gap < 1000,
  label('INTERNAL #1204 前提成立：真实拖动的源在第一次 dragover 前离开文档、窗口外松开、没有 dragend 与 mousemove，1 秒内拖入外部文件'),
  JSON.stringify({ gap, order: dragLog.map((entry) => entry.type).filter((type, index, all) => type !== all[index - 1]), start: dragLog[at('dragstart')]?.types, over: dragLog[at('dragover')]?.types, outside: outsideOvers[0]?.types }));
  rec(outsideOvers.length === 6 && outsideOvers.every((entry) => entry.taken) && layerForOutside, label('INTERNAL #1204 之后拖入的外部文件每一次 dragover 都被接管并出现提示层'), JSON.stringify({ taken: outsideOvers.map((entry) => entry.taken), layerForOutside }));
  // An outside drop on the board still places the picture (unchanged by #1027).
  await fire('drop', ...boardPoint, await transfer(['png']));
  await sleep(2500);
  rec(await layers() === internalLayers + 1, label('INTERNAL 之后外部图片落在画板仍放入画板'));

  // EDITOR #1027 输入区的展开编辑框盖在画板区上方：外部文件拖到它上面，提示层写它自己的意图（加入附件），松开后文件进附件
  await page.getByRole('button', { name: '展开编辑' }).click();
  const editor = page.getByRole('dialog');
  await editor.waitFor({ timeout: 10000 });
  const editorBox = await editor.boundingBox();
  const editorPoint = [Math.round(editorBox.x + editorBox.width / 2), Math.round(editorBox.y + editorBox.height / 2)];
  const chipsBeforeEditor = await chipsNow();
  const editorOver = await fire('dragover', ...editorPoint, await transfer(['png3']));
  const editorIntent = await h.tid('window-drop-intent').innerText().catch(() => '');
  rec(editorOver && editorIntent === '松开加入附件' && (await h.tid('window-drop-zone-board').count()) === 0, label('EDITOR 外部文件拖到展开编辑框上：提示层写“松开加入附件”，不再写放入画板'), editorIntent);
  await h.shot(`window-drop-editor-${engine}`);
  rec(await fire('drop', ...editorPoint, await transfer(['png3'])), label('EDITOR 松开后被输入区接住'));
  rec(await h.waitFor(async () => (await chipsNow()) === chipsBeforeEditor + 1, 10), label('EDITOR 文件成为输入区附件（与提示一致）'));
  await page.keyboard.press('Escape');
  await editor.waitFor({ state: 'hidden', timeout: 10000 });

  // IMPORT
  const limit = await page.evaluate(async () => { const body = await (await fetch('/api/v1/schema')).json(); return (body.schema || body).runtime.input_assets.model_import.max_bytes; });
  const imports = async () => (await h.tasksOf(session.id)).filter((task) => task.capability === 'model-import');
  const succeeded = async () => (await imports()).filter((task) => task.state === 'SUCCEEDED');
  const uploads = [];
  page.on('request', (request) => { if (request.method() === 'POST' && /\/api\/v1\/assets/.test(request.url()) && request.url().includes('purpose=model_import')) uploads.push(request.url()); });
  const stage3d = () => h.tid('stage-3d').count();
  const lastObject = () => page.evaluate((sessionId) => {
    const key = Object.keys(localStorage).find((name) => name.endsWith(sessionId) && name.includes('last-object'));
    return key ? JSON.parse(localStorage.getItem(key)).taskId : null;
  }, session.id);
  const noImageError = (lines) => !lines.some((line) => /不支持|unsupported|不是图片|not a picture|校验/i.test(line));
  // The first toast that holds every needle (the "importing" toast of the same file is replaced by its result, so wait for the result's words).
  const toastNow = async (needles, seconds = 30) => (await h.waitFor(async () => (await toasts()).find((line) => [].concat(needles).every((needle) => line.includes(needle))), seconds, 500)) || '';

  // IMPORT-A 画板已挂载（画布模式），.glb 落在右侧栏：被接管、导入成功、舞台打开
  rec(await stage3d() === 0 && (await layers()) >= 0, label('IMPORT-A 起点是画布模式（画板已挂载）'));
  const onBoardGlb = await fire('drop', 900, 400, await transfer(['glb']));
  rec(onBoardGlb, label('IMPORT-A .glb 落在画板侧被接管（preventDefault）'));
  const openedA = await toastNow(['已在画板中打开', 'model.glb']);
  rec(openedA.includes('model.glb'), label('IMPORT-A 导入成功并提示“已在画板中打开”'), openedA);
  rec(await h.waitFor(async () => (await stage3d()) > 0, 20), label('IMPORT-A 舞台打开该模型（3D 模式，画板随之卸载）'));
  const afterA = await imports();
  rec(afterA.length === 1 && afterA[0].state === 'SUCCEEDED', label('IMPORT-A 恰有一个导入 Task 且已成功'), JSON.stringify(afterA.map((task) => task.state)));
  rec(noImageError(await toasts()), label('IMPORT-A 没有图片校验报错'), (await toasts()).join(' / '));
  await h.shot(`window-drop-import-${engine}`);

  // IMPORT-B 3D 模式（画板未挂载），带骨骼与动画的 .glb 落在输入区：导入成功，提示已忽略骨骼与动画
  const box = await h.tid('studio-composer').boundingBox();
  const onComposer = await fire('drop', Math.round(box.x + box.width / 2), Math.round(box.y + box.height / 2), await transfer(['rigged']));
  rec(onComposer, label('IMPORT-B .glb 落在输入区被接管'));
  const openedB = await toastNow(['已在画板中打开', 'rigged.glb']);
  rec(openedB !== '', label('IMPORT-B 带骨骼与动画的 .glb 导入成功并提示已在画板中打开'), openedB);
  rec(await h.waitFor(async () => (await toasts()).some((line) => line.includes('已忽略骨骼与动画')), 20, 500) === true, label('IMPORT-B 提示“已忽略骨骼与动画”'));
  rec(await h.waitFor(async () => (await succeeded()).length === 2, 20), label('IMPORT-B 第二个导入 Task 成功'));
  rec(await h.tid('composer-attachment-chip').count() === chipsBeforeEditor + 1, label('IMPORT-B 输入区没有出现 3D 附件（附件数不变）'));
  rec(noImageError(await toasts()), label('IMPORT-B 没有图片校验报错'), (await toasts()).join(' / '));

  // IMPORT-C 消息列表空白处混合图片加 .glb：图片成为附件（3D 模式没有画板，改为附件），.glb 导入
  const attachedC = await h.tid('composer-attachment-chip').count();
  // A different picture from the one attached earlier: the same picture again is only highlighted, not added twice.
  await fire('drop', 200, 300, await transfer(['png2', 'glb']));
  rec(await h.waitFor(async () => (await succeeded()).length === 3, 30), label('IMPORT-C 混合拖入：.glb 导入成功'));
  rec(await h.waitFor(async () => (await h.tid('composer-attachment-chip').count()) === attachedC + 1, 10), label('IMPORT-C 混合拖入：图片成为输入区附件'));

  // IMPORT-D 两个 .glb 同时拖入：依次导入，不并发抢占舞台
  const importsBefore = (await imports()).length;
  await fire('drop', 900, 400, await transfer(['glb', 'rigged']));
  const both = await h.waitFor(async () => { const list = await imports(); return list.length === importsBefore + 2 && list.every((task) => task.state === 'SUCCEEDED') ? list : null; }, 40);
  rec(!!both, label('IMPORT-D 两个 .glb 都导入成功'));
  if (both) {
    const [earlier, later] = [...both].sort((x, y) => new Date(x.created_at) - new Date(y.created_at)).slice(-2);
    const ended = new Date(earlier.finished_at || earlier.updated_at);
    rec(new Date(later.created_at) >= ended, label('IMPORT-D 后一个在前一个结束之后才开始（依次，不并发）'), `${earlier.finished_at || earlier.updated_at} <= ${later.created_at}`);
    rec(await h.waitFor(async () => (await lastObject()) === later.id, 15), label('IMPORT-D 最后一个成功的成为当前对象'), `${await lastObject()} vs ${later.id}`);
  }

  // IMPORT-E 不在 Schema 清单里的格式（.3mf、.usdz；.fbx 自 #956 起是导入格式）：写明支持格式与上限，不发起上传
  const uploadsBefore = uploads.length;
  const unsupported = await fire('drop', 200, 300, await transfer(['3mf', 'usdz']));
  const unsupportedToast = await toastNow(['part.3mf', 'GLB'], 10);
  rec(unsupported && unsupportedToast.includes('GLB') && unsupportedToast.includes('MB'), label('IMPORT-E .3mf/.usdz 被接管并给出写明支持格式与上限的文案'), unsupportedToast);
  rec(uploads.length === uploadsBefore, label('IMPORT-E 不发起上传'));

  // IMPORT-F 超出体积上限：写明上限，不发起上传
  await fire('drop', 900, 400, await transfer(['huge'], { limit }));
  const hugeToast = await toastNow(['huge.glb', 'MB'], 10);
  rec(hugeToast.includes('MB') && hugeToast.includes('GLB') && uploads.length === uploadsBefore, label('IMPORT-F 超限文件给出写明上限的文案且不上传'), hugeToast);

  // IMPORT-G 内容不合法的 .glb：失败文案点名文件，再拖一个合法文件一步继续
  const okBefore = (await succeeded()).length;
  await fire('drop', 900, 400, await transfer(['badglb']));
  const brokenToast = await toastNow(['没有导入', 'broken.glb'], 30);
  rec(/没有导入/.test(brokenToast), label('IMPORT-G 内容不合法的 .glb 给出失败文案'), brokenToast);
  await fire('drop', 900, 400, await transfer(['glb']));
  rec(await h.waitFor(async () => (await succeeded()).length === okBefore + 1, 30), label('IMPORT-G 再拖一个合法文件一步继续，导入成功'));

  rec(await page.evaluate(() => window.__navigations) === 0, label('页面没有发生跳转'));
  await ctx.close();
  await browser.close();
}

for (const engine of ENGINES) {
  try { await run(engine); } catch (error) { rec(false, `${engine}: 脚本异常`, String(error?.message || error).slice(0, 200)); }
}
process.exit(finish(dir, { engines: ENGINES }));
