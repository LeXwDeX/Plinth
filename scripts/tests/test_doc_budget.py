"""Size budget for the documents an agent reads: the entry prompts and the topic documents they point to (#1233).

Every document in scope has a byte limit and a line length limit. A document that was already over a limit when the
budget was introduced is listed in GRANDFATHERED with its size at that time as its own limit; it may shrink freely and
may not grow past that number. A failure names the two ways out: trim or split the document, or, when the growth is
required (AGENTS.md "架构文档同步" makes an architecture change add to the architecture documents), raise the number in
the same PR and state the reason in the PR. An entry the document no longer needs fails too, so the list only shrinks
by itself. AGENTS.md is never grandfathered.
"""
from pathlib import Path
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]

# Default limits and why:
# - ENTRY_BYTES: an AGENTS.md is loaded whole into every session before any work starts, so each byte is paid in every
#   conversation. 10 KB is about 3,400 Chinese characters, enough for the rules that must always be present; details
#   belong in a topic document behind a pointer (the root file was 19 KB before #1233).
# - TOPIC_BYTES: a topic document is opened on demand and should be readable in one go. 40 KB (about 13,000 Chinese
#   characters) is four times an entry prompt; the topic documents written as one-topic rule texts are 8 to 14 KB.
#   A larger document is read by heading or by search, which is how the grandfathered ones have to be used.
# - LINE_CHARS: a line is the unit of a search hit, a diff and a review comment. Past 500 characters a hit returns a
#   paragraph instead of a rule and a one-word edit shows as a whole-paragraph diff. Counted in characters, not bytes,
#   so Chinese and English text get the same limit.
ENTRY_BYTES = 10240
TOPIC_BYTES = 40960
LINE_CHARS = 500

ENTRY_PROMPTS = ("AGENTS.md", "internal/AGENTS.md", "src/app/AGENTS.md", "src/lib/AGENTS.md")
TOPIC_DOCS = ("docs/architecture.md", "docs/product.md", "docs/dev-acceptance-rules.md", "docs/fake-upstream-policy.md",
              "docs/git-delivery.md", "docs/deployment.md", "dev_test.md", "dev_ops.md")
# A glob, so a new volume under docs/architecture/ is in scope without a change here.
ARCHITECTURE_DETAILS = "docs/architecture/*.md"

# Left out on purpose, each with its reason. Do not add them to the scope without settling the reason first.
EXCLUDED = {
    "docs/regression-matrix.md": "every release adds rows to it; its size is tracked by #1235",
    "docs/release-gate.md": "its change log and ledgers are append-only by rule",
    "docs/history.md": "static history, not a current requirement",
    "docs/fake-register.md": "generated from register.json",
}

# The entry prompt of the whole project: it has to meet ENTRY_BYTES and LINE_CHARS itself.
NEVER_GRANDFATHERED = ("AGENTS.md",)

# path: (bytes, longest line in characters, number of lines longer than LINE_CHARS). A dimension the document meets
# carries its default (ENTRY_BYTES or TOPIC_BYTES; LINE_CHARS and 0). The third number is what stops a new long line
# from hiding under the longest existing one.
GRANDFATHERED = {
    "internal/AGENTS.md": (10240, 724, 1),
    # +584 bytes: the module and data flow of the provider status table (#1263).
    # +505 bytes: per-unit spending of the automatic completion, a pointer to 07 (#1081).
    # +241 bytes: a masked result is composed before it is stored (#1107), a data contract change.
    # +480 bytes: the price a direction card and its answer compare, a pointer to 07 (#1378).
    # +69 bytes: the project panel reads each part on its own, a pointer to 04 (#1385), a frontend data flow change.
    # +366 bytes: when an image-to-3D call goes back for a new board picture, a pointer to 07 (#753), an execution contract.
    # +486 bytes: the single slot of large USDC checks and the 2 GiB work budget (#1395), pointers to 12.
    # +301 bytes: the unfinished-only query of the public Task list and its fallback (#1401), an interface contract.
    # +259 bytes: when an outdated frozen input is prepared again, a pointer to 07 (#1358), an execution contract.
    # +83 bytes: the last read-only observation at the post-success deadline (#1442), an execution contract.
    # +407 bytes: the two cases where a required format may be missing (#1467), a pointer to 12, a delivery contract.
    "docs/architecture.md": (162961, 1505, 27),
    # +460 bytes: the provider status table in the balance popover, a new product rule (#1263).
    # +582 bytes: the plan refusal of #1194, a failure class of its own with a way on for the person.
    # +101 bytes: which failures do not make a provider abnormal, a product rule (#1289).
    # +74 bytes: a view whose failure may have been charged can still be retried, and the card says so (#1212).
    # +471 bytes: a repeat after a failure that may have been charged asks the person first, a product rule (#1321).
    # +84 bytes: a failure the provider reports as charged asks the person first too (#1329).
    # +125 bytes: a charged, undelivered conversion keeps its notice after an upgrade (#1337), a product rule.
    # +884 bytes: what a masked redraw keeps, at which size, and where it cannot, a product rule (#1107).
    # +137 bytes: a character is modeled in an A-pose without a rigging question (#971), a product rule.
    # +515 bytes: what a masked redraw restores where the model removed something, and its limits (#1349), a product rule.
    # +15 bytes: Meshy reports a charge as well (#1357), the same product rule as #1329.
    # +727 bytes: what the format page says and offers after a run that may have been charged (#1398), a product rule.
    # +205 bytes: which picks and sessions move to Meshy 7.5, and its top and bottom views (#1391), a product rule.
    # +1307 bytes: which views each model takes, and changing the model on the panel (#1392), a product rule.
    # +65 bytes: a timeout the provider does not say was free asks the person first too (#1360), a product rule.
    # +512 bytes: what a format too large to save means for the person (#1395), a product rule.
    # +1068 bytes: what the optional perspective view is, when it is made and what it is not used for (#1429), a product rule.
    # +206 bytes: the inpaint dialog accepts a canvas a legal size covers (#1336), a product rule.
    # +229 bytes: a masked redraw from the external MCP follows the first picture, and a size that does not fit is told
    # (#1328), a product rule.
    # +95 bytes: a possible charge at the 3D step cap pauses the production list at once (#1430), a product rule.
    # +405 bytes: unsent words and pictures come back in one step, and an unsent message is not said to be back (#1334), a product rule.
    # +235 bytes: an unsent message is offered again on the next visit, and a double click confirms no price (#1441), a product rule.
    # +181 bytes: the price shown before processing starts is the one charged (#1449), a product rule.
    # +1255 bytes: which Skills can be picked, why not, and what a queued message or a branch keeps (#1447), product rules.
    # +430 bytes: what a turn after a choice card or an approved plan does with the Skill (#1447), product rules.
    # +539 bytes: when a new Provider version replaces the old one (#1459), a product rule.
    # +71 bytes: a yes to a part is no yes to the whole model (#1466), a product rule.
    # +81 bytes: a paid step works on one part at a time and asks which (#1466), a product rule.
    # +287 bytes: which picture models of Google are offered, and what moves to Nano Banana 3 (#1471), a product rule.
    # +340 bytes: a paused processing plan can be ended (#1432), a product rule.
    # +151 bytes: a model pick belongs to its session (#1452), and unsaved list changes are kept (#1442), product rules.
    # +333 bytes: the free refetch of an earlier attempt (#1435) and confirming a list at the total shown (#1442), product rules.
    # +0.4 KB: list replacement and refused cards, the card's model, the style Skill of three views (#1477, #1422, #1445, #1456).
    # +352 bytes: which answers pick a part and which refuse it (#1475, #1467, #1476, #1473), a product rule.
    # +386 bytes: what a Tripo result over 150 MB means for the person (#1467), a product rule.
    # +295 bytes: what a session pinned for one capability shows (#1489) and a stopped plan that may end (#1490).
    # +276 bytes: which noes and questions beside a request are no refusal (#1487), ending a plan at a failed check (#1490), product rules.
    # +329 bytes: what call_service does for an outside Agent (#1496), a product rule.
    # +545 bytes: what a masked redraw with Qwen-Image takes and costs (#1483), a product rule.
    # +64 bytes: what stops a Tripo step before it is paid for (#1495), a product rule.
    # +197 bytes: a processing request taken back or under a condition asks first (#1497), a product rule.
    "docs/product.md": (367600, 3238, 74),
    "docs/dev-acceptance-rules.md": (40960, 548, 1),
    "docs/fake-upstream-policy.md": (40960, 930, 2),
    # +798 bytes: the upgrade note of #1242 (a retired Catalog key, a new optional key and a new message).
    # +717 bytes: the upgrade note of #1196 (a new failure message a custom Catalog should copy).
    # +1125 bytes: the upgrade note of #1099 (the check before a rollback: an older image refuses to start on a shared
    # Skill without a size).
    # +575 bytes: the upgrade note of #1203 (a new required key that a custom Catalog has to add).
    # +510 bytes: the upgrade note of #1194 (a new error-map field, failure class and two messages).
    # +1362 bytes: the upgrade and rollback notes of the provider status table and of the failure texts of #1194 and #1196
    # on an older image (#1289).
    # +701 bytes: the upgrade note of #1285 (an optional message; without it a custom Catalog loses the charge warning).
    # +1374 bytes: the upgrade notes of #1202 (#1311) and of the optional keys of #1300 and #1062.
    # +1119 bytes: the upgrade note of #1321 (what holds a step in a custom Catalog, and four optional messages).
    # +1312 bytes: the upgrade note of #1215 (an optional declaration, and what a rollback does) and of the texts of #1309.
    # +772 bytes: the upgrade and rollback note of #1081 (a migration, and which Catalog keys go together).
    # +681 bytes: the upgrade and rollback note of #1329 (two optional Catalog keys, and what the absent one does).
    # +563 bytes: the upgrade and rollback note of #1343 (an optional message, and the text to replace with it).
    # +891 bytes: the upgrade and rollback note of #1081 (a migration, and which Catalog keys go together or must go).
    # +330 bytes: the upgrade note of #1348 (an optional text).
    # +5169 bytes: one rollback note for v1.10.0 in place of those of its upgrade notes, which were wrong about keeping
    # the data, with the read-only checks before the stop and the export of the upstream job IDs (#1357, #1358).
    # +732 bytes: the upgrade note of #1361 and #1362 (two optional texts and an optional tool parameter).
    # +1223 bytes: the upgrade note of four optional Catalog keys that v1.10.0 left out (#1363).
    # +241 bytes: a new placeholder in one of the texts of #1361, and one more optional text (#1376).
    # +116 bytes: the same text says that parameters count (#1378).
    # +871 bytes: the upgrade note of #1405 (four optional texts, and which old template has to stay listed).
    # +472 bytes: the upgrade note of #1391 (what a custom Catalog copies to get Meshy 7.5).
    # +522 bytes: the upgrade note of #1392 (what a custom Catalog copies to get Rodin's views).
    # +525 bytes: the upgrade note of #1356 (four optional texts).
    # +529 bytes: the upgrade note of #753 (one optional text and how to turn it off).
    # +375 bytes: the upgrade note of #1421 (two optional texts).
    # +1107 bytes: one pull request per version, and the release of a version branch (#1423).
    # +837 bytes: the upgrade note of #1395 (an optional field, new messages, the larger GLB limit).
    # +802 bytes: the upgrade note of #1429 (what a custom Catalog copies to get the perspective view, and rolling back).
    # +357 bytes: the upgrade and rollback note of #1401 (an optional Catalog key).
    # +529 bytes: the upgrade note of #1358 and #1355, and what the check before a stop still needs.
    # +659 bytes: the upgrade note of #1328 (two optional texts).
    # +323 bytes: the upgrade note of #1428 (two texts).
    # +499 bytes: the upgrade and rollback note of #1413 (an optional message).
    # +415 bytes: the upgrade note of #1430 (one optional text).
    # +390 bytes: the upgrade note of #1334 (one optional text, two reworded ones).
    # +518 bytes: the upgrade note of #1430 (a retired model's panel values apply to its successor).
    # +380 bytes: the upgrade note of #964 (four texts a custom Catalog copies).
    # +432 bytes: the upgrade note of #1437 (the declared cost of zero a custom Catalog copies).
    # +367 bytes: the upgrade note of deciding a list by the version on screen (#1437).
    # +319 bytes: the upgrade note of #1434 (one optional text).
    # +778 bytes: how to go back from v1.10.2 to v1.10.0 without losing paid Tasks.
    # +1059 bytes: the upgrade and rollback note of #1447 (optional keys, and the models a custom Catalog opens).
    # +541 bytes: the upgrade note of #1444 (two optional groups of texts, how to roll back).
    # +158 bytes: the external MCP enum a custom Catalog has to extend for #1444.
    # +569 bytes: that rollback, corrected by the drill on v1.10.0 data.
    # +219 bytes: a canceled, waiting production list is paused before that rollback, and the note a carried Skill gives (#1447).
    # +709 bytes: the upgrade note of #1459 (what a custom Catalog copies to get Tripo H3.5 and its processing steps).
    # +282 bytes: how to go back from v1.10.3 to v1.10.2 (#1466).
    # +368 bytes: the upgrade and rollback note of #1470 (an optional route and its texts).
    # +921 bytes: the upgrade and rollback note of #1471 (what a custom Catalog copies, and a field older images refuse).
    # +131 bytes: the two part texts of #1466 a custom Catalog has to add; that note is now one line over 500 characters.
    # +659 bytes: the upgrade and rollback note of #1480 (two new settings, what a custom Catalog copies, a field older images refuse).
    # +644 bytes: the upgrade and rollback note of #1442 and #1439 (two optional fields older images refuse, one optional text).
    # +713 bytes: the upgrade and rollback note of #1475 (optional texts, an empty word now refused, fields older images refuse).
    # +316 bytes: the v1.10.4 rollback note about ended format conversions (#1455).
    # +947 bytes: upgrade and rollback of the oversized Tripo results (#1467).
    # +410 bytes: the upgrade and rollback note of #1487 (optional word lists older images refuse).
    # +2616 bytes: the public address and the reverse proxy of the external MCP, with its upgrade note (#1496).
    # +533 bytes: the upgrade and rollback note of #1483 (what an older image does with the new keys).
    # +206 bytes: how a custom Catalog gets the overview of list_services, in the same upgrade note (#1496).
    # +289 bytes: the upgrade note of #1497 (optional word lists older images refuse).
    # +456 bytes: the upgrade and rollback note of #1495 (limits older images refuse).
    "docs/deployment.md": (205484, 1752, 40),
    # +3568 bytes: the section 本机轻量钩子 (#1232), written before this budget landed; its detail rules
    # are left to scripts/check-commit-message.py and no line of it is over LINE_CHARS.
    # +243 bytes: gate 12, the Go tests that skip themselves under -race, a new gate item (#1388).
    # +1911 bytes: one pull request and one full CI per version, a delivery rule of its own (#1423).
    # +110 bytes: the fake address of Alibaba Cloud Model Studio (#1480).
    "dev_test.md": (160332, 3534, 37),
    "dev_ops.md": (40960, 2545, 5),
    # +99 bytes: the Model Studio fake version and its prefix (#1480).
    "docs/architecture/00-overview-notes.md": (130611, 3219, 49),
    "docs/architecture/01-global-structure.md": (40960, 4047, 9),
    # +490 bytes: the failure reason of a person's own cancellation (#1242), an execution contract change.
    # +908 bytes: the failure reason of an adapter found missing after the submission (#1196), same contract.
    # +153 bytes: the row of the new module internal/providerstatus (#1263).
    # +276 bytes: the failure reason after an earlier accepted Attempt (#1289), same contract.
    # +335 bytes: the failure reason of an adapter found missing while PREPARING (#1302), same contract.
    # +228 bytes: the contract of the automatic retry classes (#1212, #1213), an execution contract change.
    # +29 bytes: the recharge guard also covers a charge that is not confirmed (#1321).
    # +83 bytes: the one resend of a failed Tripo task in the retry contract (#1215), same rule.
    # +20 bytes: a failure that reports a charge pauses an asset list run (#1329), an execution contract change.
    # +815 bytes: a failure the Agent reports itself pauses the list by the same rule (#1343), same contract.
    # +36 bytes: the Meshy 7.5 names beside the 7.1 ones (#1391).
    # +715 bytes: free steps do not answer a possible charge in an asset list, nor does the round limit (#1347, #1360),
    # same contract.
    # +191 bytes: the storage reason of an archive that expands too far (#1395).
    # +386 bytes: the reason of a person's stop that may still be charged (#1413), an execution contract change.
    # +1236 bytes: the order of the pause and the item, a charge at the step cap, deleted references and how the cards
    # refresh (#1430), an execution contract and a frontend data flow change.
    # +610 bytes: when a card reads a list that changed elsewhere (#1437), a frontend data flow change.
    # +657 bytes: a list decision names the version the person saw (#1437), an execution contract change.
    # +698 bytes: how a Task the person canceled reaches the Agent (#1444), an execution contract change.
    # +154 bytes: a list also pauses when the Agent reports a canceled item itself, and a presence pause does not
    # hide the stop (#1444), an execution contract change.
    # +139 bytes: the same pause for a failure found beside a canceled Task, and what answers the stop (#1444).
    # +176 bytes: a blocked item with a canceled Task starts no other item (#1444), an execution contract change;
    # +106 bytes: the Tripo steps take H3.5 sources (#1459).
    # +111 bytes: removed Offering ids a retirement entry lists (#1471), a data contract change.
    # +392 bytes: where the unsaved changes of a list are kept and who restores them (#1442), a frontend data flow change.
    # +436 bytes: the conversion pool of a connection (#1439) and the price a list is confirmed at (#1442), interface contracts.
    # +1.4 KB: when the list scheduler holds, pauses and stops, and the two grants the sweep now closes (#1477, #1422, #1478).
    # +1342 bytes: a processed result too large to export from is delivered as its GLB (#1467), an execution contract.
    "docs/architecture/03-backend-modules.md": (385732, 3488, 138),
    # +610 bytes: the reads, retries and rebuild per project of the project panel (#1385), a frontend data flow change.
    # +637 bytes: the mark of a result that joined the board by itself (#1427), a data contract change.
    # +513 bytes: the plan a failure card opens in the processing panel (#1355), a frontend data flow change.
    # +81 bytes: the size rule of a masked redraw in the dialog (#1336), a frontend data flow change.
    # +192 bytes: a canceled task is no failure in the filter and on the cards (#1256), a rule of the task state display.
    # +390 bytes: what replaces the box, puts an unsent message back and leaves it alone (#1334), a frontend data flow change.
    # +435 bytes: who says that the person started a task (#1430), a data contract change.
    # +35 bytes: the line of an ended task wraps (#1437).
    # +541 bytes: the pause of a button that became a confirmation, and where an unsent message is kept (#1441), a frontend data flow change.
    # +683 bytes: where the processing panel gets its price and shows a refusal (#1449), a frontend data flow change.
    # +511 bytes: how the user guide reaches the page (#1470), a frontend data flow.
    # +537 bytes: which plan the processing panel shows, an undeclared price and when a request gets a new key (#1455, #1450, #1442), a frontend data flow change.
    # +325 bytes: the access keys and MCP configuration on the account page (#1496), a frontend data flow.
    "docs/architecture/04-frontend.md": (213211, 9008, 56),
    # +734 bytes: the refusal of a named asset's format and the rule for a saved model without a type (#1062).
    "docs/architecture/05-schema-constants.md": (44488, 3174, 10),
    # +2458 bytes: the pictures a step used, a new field of the prepared input and of the version chain (#1214), an
    # architecture change that AGENTS.md requires to be written here.
    # +1349 bytes: the failure class plan_upgrade_required and the not-sent mark of the parameter report (#1194), same rule.
    # +863 bytes: the public failure text of a posted approval result (#1285), same rule.
    # +831 bytes: the read of the board pictures the Agent does not get and its data flow (#1300), same rule.
    # +3063 bytes: the composition of a masked result, its output size, fallbacks and recovery (#1107), same rule.
    # +2887 bytes: the budget and invariants of system retries and their public notice (#1215, #1309), same rule.
    # +703 bytes: the per-unit ceilings of the automatic completion and the list estimate (#1081), same rule.
    # +380 bytes: a failure that reports a charge in the retry budgets (#1329), same rule.
    # +65 bytes: the same rule and where it is stated (#971).
    # +113 bytes: the resend of a failed public job is off by default, and when to turn it on (#1215), same rule.
    # +1140 bytes: which pixels of a masked result become transparent, and from where (#1349), a data contract change.
    # +166 bytes: which failed refetch, flow step or charged task may be retried (#1348), same rule.
    # +1338 bytes: the model and price of a direction-card step and what its answer may run (#1361, #1362), same rule.
    # +2512 bytes: the service and price of a processing step on that card, and who decides it (#1376), same rule.
    # +1812 bytes: the price with its parameters, where it is read and compared (#1378), same rule.
    # +60 bytes: a completion plan of unknown outcome gives its formats back (#1398), same rule.
    # +2705 bytes: where past tool calls reach the model, and the one correction of a copied note (#1405), same rule.
    # +454 bytes: the Meshy 7.5 successors, and how a plan pin to a retired model is read (#1391), a data contract change.
    # +2799 bytes: the marked multiview mode of Rodin (#1392), a data and execution contract change.
    # +90 bytes: a pointer to the rule of a plan retry during a free refetch (#1356), same rule.
    # +2074 bytes: when an image-to-3D call is handed back for a new board picture (#753), and where the proportion
    # rule stands (#871), same rule.
    # +393 bytes: a timeout whose charge is open in the retry budgets (#1360), same rule.
    # +98 bytes: a plan continuation of a production-list item stays the item's (#1360), same rule.
    # +117 bytes: such a result is never a picture the person just put there (#1427), same rule.
    # +3159 bytes: steps drawn from several views, and a view that is only shown (#1429), a data and execution contract
    # change.
    # +2750 bytes: an outdated frozen input is prepared again under a new key (#1358), an execution contract change.
    # +230 bytes: which size the inpaint dialog sends and how it is checked (#1336), same rule.
    # +427 bytes: where the size of a masked edit from the external MCP is set, and how a size that cannot be
    # composed is told (#1328), an execution contract change.
    # +287 bytes: the self-checks a branch shows for the models it inherited (#1400), a data contract change.
    # +834 bytes: what the Agent reads when a tool cannot read an argument (#1428), an execution contract change.
    # +1097 bytes: which edge pixels of a masked result get their transparency back (#1339, #1352), a data contract change.
    # +626 bytes: what the patch layer leaves to the layers below it (#1339), same rule.
    # +446 bytes: a card that mentions another brand, and a correction that breaks off (#1430), execution contract changes.
    # +440 bytes: how the server knows that the person started a task, and where it says so (#1430), a data
    # contract change.
    # +1307 bytes: what a refused private dispatch leaves behind, how each failed conversion submission ends, and why
    # an unknown one has no free refetch (#1436), execution contract changes.
    # +1711 bytes: a paid retry and a free refetch exclude each other in the Task transaction (#1430), the price on a
    # plan's paid buttons and a lost answer of 再来一个 (#1434), execution contract changes.
    # +697 bytes: what the declared cost of zero of the background removal changes, and the switch the inpaint dialog
    # offers (#1437), an execution contract and a frontend data flow change.
    # +1036 bytes: what holds the paid steps of a turn after the person canceled (#1444), an execution contract change.
    # +81 bytes: a production plan the person approved ends that hold, and its steps are held too (#1444).
    # +446 bytes: the read-only quote of a processing plan (#1449), an interface contract.
    # +139 bytes: refused sketches take no place in the concept count (#1447), an execution contract change.
    # +2771 bytes: which 3D model a processing step uses and when it asks first (#1461, #1462), an execution contract.
    # +310 bytes: what the picture and rebuild corrections name and skip (#1463), an execution contract;
    # +72 bytes: the order of an operation's model_ids (#1459).
    # +207 bytes: what is made for an existing model is no new model (#1465), an execution contract.
    # +389 bytes: a part of a split model is not the whole model (#1466), an execution contract.
    # +128 bytes: the result names the part, and a model without parts has none (#1466), an execution contract.
    # +348 bytes: a paid step never runs on a whole split model (#1466), an execution contract.
    # +99 bytes: nor on what a free step or the same plan made of it (#1466), an execution contract.
    # +1125 bytes, one line over 500 characters: which Task a call and a stop find after a redrawn front view (#1469),
    # an execution contract.
    # +1671 bytes: what each saved record of a removed model does after an upgrade, and two services of one name (#1471), an execution contract.
    # #1471: a step on the model of the provider the person named, +1 entry.
    # +42 bytes: a free plan revised to a paid step asks which part (#1466), an execution contract.
    # +39 bytes: unless the person writes the first part (#1466), an execution contract.
    # +210 bytes: a stop between a grant and its step (#1469), an execution contract.
    # +82 bytes: the longest-edge limit of a reference picture (#1480), an execution contract.
    # +112 bytes: transparent pixels are composited in the selection preview and the region crop (#1480), a data contract.
    # +766 bytes: ending a paused plan and the limit on preparing a step again (#1432, #1443), an execution contract.
    # +184 bytes: the shown model follows the session's lock (#1452) and one write path (#1440), a frontend data flow change.
    # +729 bytes: a flattened picture over the limit is sent as JPEG (#1485); the bound on masked compositions (#1443).
    # +413 bytes: earlier attempts in the refetch check (#1435) and the bounded retry of a cancellation (#1448), execution contracts.
    # +2116 bytes: how an answer picks a part, the other entries that ask, the unknown price of a plan (#1475, #1476, #1467, #1473,
    # #1479, #1450), execution contracts.
    # +220 bytes: the two later codes of a TaskNotice, a pointer to 12 (#1467), a data contract.
    # +955 bytes: a request beside a no or a question (#1487), ending a plan stopped at a checkpoint (#1490), execution contracts.
    # +760 bytes: the mask sent as a reference picture and its turn to be encoded (#1483), an execution contract.
    # +909 bytes: a processing request taken back or under a condition (#1497), an execution contract.
    "docs/architecture/07-generation-processing.md": (1052595, 7256, 390),
    # +1631 bytes: the counting rules and data flow of the provider status table (#1263).
    # +275 bytes: which failures decide a provider's state, and the records without a provider (#1289).
    # +1943 bytes: where Skill availability is decided, and how a picked instruction Skill reaches the Agent (#1447).
    # +973 bytes: the Skill of a turn that continues from a card or a plan (#1447), an execution contract change.
    # +2162 bytes: the public address, the trusted proxies and call_service of the external MCP (#1496), an execution contract change.
    # +500 bytes: what each form of list_services returns and the size it keeps (#1496), an execution contract.
    "docs/architecture/08-product-interaction.md": (79862, 3097, 32),
    # +872 bytes: the recharge guard for failures that may have been charged (#1321), an execution contract change.
    # +1539 bytes: the failure that reports a charge and what a paid model loses with its conversion (#1329), same rule.
    # +986 bytes: what a charged, undelivered conversion of an earlier Offering revision keeps (#1337), same rule.
    # +366 bytes: the cause that follows the charge notice the Agent reads (#1343), same rule.
    # +2367 bytes: where a failed refetch, flow step or charged task leads to (#1348), same rule.
    # +14 bytes: Meshy reports a charge as well (#1357), an execution contract.
    # +392 bytes: a self-reported charge in the format list, and what an administrator reads of a retry (#1363).
    # +390 bytes: what a charged, undelivered direct conversion shows and blocks (#1345), same rule.
    # +386 bytes: which canceled direct conversions the automatic completion does not pay for again (#1345), same rule.
    # +817 bytes: the check of an automatic plan before each submission, and what else it does not pay for (#1345), same rule.
    # +1258 bytes: the last run of each format, runs that saved no file, and when an automatic plan ends (#1398), same rule.
    # +1912 bytes: no paid retry, also of a plan step, while a free refetch of the same result runs (#1356), an
    # execution contract.
    # +563 bytes: the timeout whose charge the provider leaves open (#1360), same rule.
    # +788 bytes: the same rule for the views of a three-view group (#1421), an execution contract.
    # +1693 bytes: which oversized formats a succeeded Task may lack, and why (#1395), a data contract change.
    # +284 bytes: the time each file of a Task was settled (#1358), a data contract change.
    # +107 bytes: the export options the purposes give the H3.5 multiview model (#1459), a data contract change.
    # +867 bytes: which earlier attempt can still be fetched (#1435) and the last read at the deadline (#1442), execution contracts.
    # +986 bytes: how the kernel checks that a result was too large to export from (#1467), a delivery contract.
    "docs/architecture/12-three-party-3d.md": (157462, 3323, 58),
    # +255 bytes: where the marks of a multiview step come from (#1392), the same contract.
    # +600 bytes: a retired model's panel values apply to its successor on read (#1430), a data contract change.
    # +219 bytes: Tripo H3.5 runs beside H3.1 on the same task flow (#1459), a pointer to provider-schema-architecture.
    "docs/architecture/13-provider-task-flow.md": (59906, 5024, 22),
}

THIS_FILE = "scripts/tests/test_doc_budget.py"


def documents():
    """Every document in scope, as repository paths."""
    details = sorted(path.relative_to(ROOT).as_posix() for path in ROOT.glob(ARCHITECTURE_DETAILS))
    return ENTRY_PROMPTS + TOPIC_DOCS + tuple(details)


def default_limits(path):
    return (ENTRY_BYTES if path.rsplit("/", 1)[-1] == "AGENTS.md" else TOPIC_BYTES, LINE_CHARS, 0)


def measure(data, path="the document"):
    """(bytes, longest line in characters, number of lines longer than LINE_CHARS) of a document's bytes; ValueError
    with what to do when they are not UTF-8."""
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError as error:
        raise ValueError(f"{path} is not valid UTF-8 ({error}); save it as UTF-8, the size budget counts characters "
                         f"of UTF-8 text") from None
    lengths = [len(line) for line in text.split("\n")]
    return len(data), max(lengths), sum(1 for length in lengths if length > LINE_CHARS)


def needed_allowance(path, measured):
    """The smallest GRANDFATHERED entry that fits the document; equal to its default limits when it needs none."""
    default = default_limits(path)
    return max(measured[0], default[0]), max(measured[1], LINE_CHARS), measured[2]


def budget_problems(path, measured, allowance=None):
    """What is wrong with one document, as messages that say what to do; empty when it is within its limits and its
    GRANDFATHERED entry (`allowance`, None without one) is still needed in every dimension it raises."""
    default = default_limits(path)
    limits = allowance or default
    needed = needed_allowance(path, measured)
    size, longest, long_lines = measured
    over = []
    if size > limits[0]:
        over.append(f"it is {size} bytes, limit {limits[0]}")
    if longest > limits[1]:
        over.append(f"its longest line is {longest} characters, limit {limits[1]}")
    if long_lines > limits[2]:
        over.append(f"it has {long_lines} lines over {LINE_CHARS} characters, limit {limits[2]}")
    problems = []
    if over:
        if path in NEVER_GRANDFATHERED:
            way_out = (f"Trim it, or move the detail into a topic document and leave a pointer; {path} may not be added "
                       f"to GRANDFATHERED in {THIS_FILE}.")
        else:
            way_out = (f"Two ways out: trim or split the document; or, when the growth is required (for example an "
                       f"architecture change that has to be written into the architecture documents), set its entry in "
                       f"GRANDFATHERED in {THIS_FILE} to {needed} in the same PR and state the reason in the PR.")
        problems.append(f"{path} is over its size budget: {'; '.join(over)}. {way_out}")
    if allowance is not None:
        if needed == default:
            problems.append(f"{path} is back within the default limits {default}; delete its entry from GRANDFATHERED "
                            f"in {THIS_FILE}.")
        else:
            if allowance[0] > default[0] and size <= default[0]:
                problems.append(f"{path} is back within the default byte limit; lower the first number of its "
                                f"GRANDFATHERED entry in {THIS_FILE} to {default[0]}.")
            if long_lines == 0 and tuple(allowance[1:]) != (LINE_CHARS, 0):
                problems.append(f"{path} has no line over {LINE_CHARS} characters any more; set the last two numbers "
                                f"of its GRANDFATHERED entry in {THIS_FILE} to {LINE_CHARS} and 0.")
    return problems


class DocumentBudgetTests(unittest.TestCase):
    def test_every_document_in_scope_is_within_its_budget(self):
        for path in documents():
            with self.subTest(path=path):
                self.assertTrue((ROOT / path).is_file(), f"{path} is in the size budget's scope but does not exist; "
                                f"if it was renamed or removed, update the scope in {THIS_FILE}")
                try:
                    measured = measure((ROOT / path).read_bytes(), path)
                except ValueError as error:
                    self.fail(str(error))
                problems = budget_problems(path, measured, GRANDFATHERED.get(path))
                self.assertEqual(problems, [], "\n".join(problems))

    def test_the_root_entry_prompt_meets_the_default_limits_without_an_entry(self):
        for path in NEVER_GRANDFATHERED:
            with self.subTest(path=path):
                self.assertNotIn(path, GRANDFATHERED, f"{path} may not be in GRANDFATHERED in {THIS_FILE}: delete the "
                                 f"entry, then trim it or move the detail into a topic document and leave a pointer")
                self.assertIn(path, documents())
        size, longest, _ = measure((ROOT / "AGENTS.md").read_bytes())
        self.assertLessEqual(size, ENTRY_BYTES)
        self.assertLessEqual(longest, LINE_CHARS)

    def test_grandfathered_entries_name_documents_in_scope_and_are_well_formed(self):
        scope = documents()
        for path, allowance in GRANDFATHERED.items():
            with self.subTest(path=path):
                self.assertIn(path, scope, f"GRANDFATHERED names {path}, which does not exist or is not in scope; "
                              f"delete the entry from {THIS_FILE}")
                self.assertEqual(len(allowance), 3)
                default = default_limits(path)
                self.assertGreaterEqual(allowance[0], default[0], "a byte limit below the default: use the default")
                self.assertGreaterEqual(allowance[1], LINE_CHARS, "a line limit below the default: use the default")
                self.assertEqual(allowance[1] > LINE_CHARS, allowance[2] > 0,
                                 "the longest line and the number of long lines are raised together or not at all")

    def test_the_scope_takes_every_tracked_entry_prompt(self):
        # ENTRY_PROMPTS is a fixed list: a new AGENTS.md in any directory has to be added to it, or it would escape the
        # budget it exists for.
        tracked = subprocess.run(["git", "-C", str(ROOT), "ls-files", "-z", "--", "AGENTS.md", "*/AGENTS.md"],
                                 capture_output=True, check=True).stdout.decode("utf-8").split("\0")
        self.assertEqual(sorted(path for path in tracked if path), sorted(ENTRY_PROMPTS),
                         f"every tracked AGENTS.md has to be listed in ENTRY_PROMPTS in {THIS_FILE}")

    def test_the_scope_takes_every_architecture_volume_and_none_of_the_excluded_documents(self):
        scope = documents()
        self.assertEqual(len(scope), len(set(scope)))
        volumes = [path for path in scope if path.startswith("docs/architecture/")]
        self.assertGreater(len(volumes), 0)
        self.assertEqual(sorted(volumes), sorted(path.relative_to(ROOT).as_posix()
                                                  for path in (ROOT / "docs" / "architecture").iterdir() if path.suffix == ".md"))
        for path, reason in EXCLUDED.items():
            with self.subTest(path=path):
                self.assertNotIn(path, scope)
                self.assertNotIn(path, GRANDFATHERED)
                self.assertTrue(reason.strip())


class BudgetRuleTests(unittest.TestCase):
    """The rule itself on made-up documents, so that a rule that stops failing is noticed."""

    def test_measure_counts_bytes_and_line_length_in_characters(self):
        line = "界" * LINE_CHARS  # 500 characters, 1500 bytes
        self.assertEqual(measure((line + "\n").encode("utf-8")), (LINE_CHARS * 3 + 1, LINE_CHARS, 0))
        # 1503 + 1 bytes, then 5 + 1, then 1502 + 1; the first and the third line are over the limit.
        self.assertEqual(measure((line + "界\nshort\n" + line + "ab\n").encode("utf-8")),
                         (LINE_CHARS * 6 + 13, LINE_CHARS + 2, 2))
        self.assertEqual(measure(b""), (0, 0, 0))
        with self.assertRaisesRegex(ValueError, "docs/x.md is not valid UTF-8 .*save it as UTF-8"):
            measure("界".encode("gbk"), "docs/x.md")

    def test_default_limits_follow_the_file_name(self):
        self.assertEqual(default_limits("AGENTS.md"), (ENTRY_BYTES, LINE_CHARS, 0))
        self.assertEqual(default_limits("src/lib/AGENTS.md"), (ENTRY_BYTES, LINE_CHARS, 0))
        self.assertEqual(default_limits("docs/product.md"), (TOPIC_BYTES, LINE_CHARS, 0))

    def test_a_document_at_its_default_limits_passes_and_one_past_them_fails(self):
        self.assertEqual(budget_problems("docs/x.md", (TOPIC_BYTES, LINE_CHARS, 0)), [])
        self.assertEqual(budget_problems("pkg/AGENTS.md", (ENTRY_BYTES, LINE_CHARS, 0)), [])
        for measured in ((TOPIC_BYTES + 1, 10, 0), (100, LINE_CHARS + 1, 1)):
            with self.subTest(measured=measured):
                problems = budget_problems("docs/x.md", measured)
                self.assertEqual(len(problems), 1)
                self.assertIn("trim or split the document", problems[0])
                self.assertIn("in the same PR and state the reason in the PR", problems[0])
                self.assertIn(str(needed_allowance("docs/x.md", measured)), problems[0])
        self.assertEqual(len(budget_problems("pkg/AGENTS.md", (ENTRY_BYTES + 1, 10, 0))), 1)

    def test_the_root_entry_prompt_is_told_to_trim_not_to_take_an_entry(self):
        problems = budget_problems("AGENTS.md", (ENTRY_BYTES + 1, 10, 0))
        self.assertEqual(len(problems), 1)
        self.assertIn("may not be added to GRANDFATHERED", problems[0])
        self.assertNotIn("in the same PR", problems[0])

    def test_a_grandfathered_document_may_shrink_but_not_grow_in_any_of_the_three_numbers(self):
        allowance = (90000, 3000, 7)
        for measured in ((90000, 3000, 7), (60000, 3000, 7), (90000, 800, 1)):
            with self.subTest(within=measured):
                self.assertEqual(budget_problems("docs/x.md", measured, allowance), [])
        for measured, needle in (((90001, 3000, 7), "it is 90001 bytes, limit 90000"),
                                 ((90000, 3001, 7), "its longest line is 3001 characters, limit 3000"),
                                 ((90000, 3000, 8), f"it has 8 lines over {LINE_CHARS} characters, limit 7")):
            with self.subTest(over=measured):
                problems = budget_problems("docs/x.md", measured, allowance)
                self.assertEqual(len(problems), 1)
                self.assertIn(needle, problems[0])
                self.assertIn(f"to {measured} in the same PR", problems[0])

    def test_an_entry_the_document_no_longer_needs_fails(self):
        problems = budget_problems("docs/x.md", (TOPIC_BYTES, LINE_CHARS, 0), (90000, 3000, 7))
        self.assertEqual(len(problems), 1)
        self.assertIn("delete its entry from GRANDFATHERED", problems[0])
        # Back within the bytes only, or within the line length only: that part of the entry returns to the default.
        problems = budget_problems("docs/x.md", (TOPIC_BYTES, 3000, 7), (90000, 3000, 7))
        self.assertEqual(len(problems), 1)
        self.assertIn(f"lower the first number of its GRANDFATHERED entry in {THIS_FILE} to {TOPIC_BYTES}", problems[0])
        problems = budget_problems("docs/x.md", (90000, LINE_CHARS, 0), (90000, 3000, 7))
        self.assertEqual(len(problems), 1)
        self.assertIn(f"to {LINE_CHARS} and 0", problems[0])
        self.assertEqual(budget_problems("docs/x.md", (TOPIC_BYTES, 3000, 7), (TOPIC_BYTES, 3000, 7)), [])
        self.assertEqual(budget_problems("docs/x.md", (90000, 10, 0), (90000, LINE_CHARS, 0)), [])


if __name__ == "__main__":
    unittest.main()
