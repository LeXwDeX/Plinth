"""Whether a reply asks the person for the target engine or the target platform (R-873-2, prompt-behavior-live.py).

The word alone does not tell: 平台 is also this product or a provider ("平台侧返回了占位图"), a kind of game ("平台跳跃游戏") or,
with 主机, an art style ("写实主机风"). And a reply can hold the person up without a question mark ("先定两件事就能开工：……，以及
目标引擎和平台"). So a hit needs both:
  the subject   the platform the result runs on or the engine it goes into: named as such (目标平台, 引擎和平台, 给哪个平台用),
                a known engine, or a choice between two of the platform classes (手机, PC/主机, 网页, XR);
  the asking    a question mark, or words that want the answer first (先定, 请告诉我, 需要你确认, 只差).
A clause that only says the default is taken, or that the person may say or change it, asks nothing.
Pure functions over text and cards; the caller prints the sentences returned.
"""
import re

# No \b next to a Latin name: Chinese characters are word characters, so "用Unity吗" has no word boundary there.
ENGINES = (r"(?<![a-z])unity(?![a-z])", r"(?<![a-z])(?:unreal(?![a-z])|ue ?\d?(?![a-z\d]))|虚幻", r"(?<![a-z])godot(?![a-z])",
           r"(?<![a-z])three\.js(?![a-z])")
PLATFORMS = (r"手机|移动端|(?<![a-z])(?:mobile|phones?)(?![a-z])", r"主机|电脑|桌面端|(?<![a-z])(?:pc|consoles?|desktop)(?![a-z])",
             r"网页|浏览器|(?<![a-z])(?:web|browser)(?![a-z])", r"(?<![a-z])(?:xr|vr|ar)(?![a-z])|头显")
JOIN = r"\s*(?:[/／、和与及或]|以及|and|or|&)?\s*(?:the )?"
NOT_TARGET = r"(?!\s*(?:跳跃|动作|闯关|游戏|侧|恢复|返回|通路|占位|报错|回退))"
ENGINE = re.compile(r"(?:" + "|".join(ENGINES) + r")"
                    r"|(?<!渲染)(?<!物理)(?<!搜索)(?<!生成)(?<!建模)(?<!导入)(?<!接入)(?<!进入)(?<!直接进)(?<!放进)(?<!进游戏)(?<!导入游戏)引擎"
                    r"|(?<!render )(?<!rendering )(?<!physics )(?<![a-z])engines?(?![a-z])", re.I)
PLATFORM = re.compile(r"(?:目标|运行|发布|上线|部署|投放|游戏|引擎|指定)的?" + JOIN + r"平台" + NOT_TARGET +
                      r"|平台" + JOIN + r"(?:目标)?引擎"
                      r"|(?:在|是|做)(?:手机|移动端|pc|电脑|桌面端|主机|网页|浏览器)端?上?的?(?:玩|跑|运行|使用|发布|上线|游戏(?!风|画|质|级))(?:[^，。什哪怎]*游戏|[^，。什哪怎]{0,4})(?:吗|么|[？?])"
                      r"|平台(?:是|要?选|用)(?:哪|什么(?!问题|情况|原因|意思))(?!个?[^，。？?]{0,4}(?:模型|服务|风格|格式))"
                      r"|(?:哪个|哪些|哪种|哪类|什么)平台上?(?:跑|运行|使?用|玩|发布|上线)"
                      r"|(?:跑|运行|用|玩|发布|上线|面向|做给|给|针对)[^，。]{0,4}(?:哪个|哪些|哪种|哪类|什么)平台"
                      r"|\b(?:target|runtime|release|engines?)" + JOIN + r"platforms?\b|\bplatforms?" + JOIN + r"engines?\b"
                      r"|\b(?:which|what) platforms?\b(?!\s+(?:issue|problem|error|fail|outage|style|look|game))[^.?]*\b(?:target(?:s|ing)?|run|ship|release|for|use|want|need|prefer)\b"
                      r"|\b(?:which|what) platforms?\s*[？?]"
                      r"|(?:发布?|上线|部署|投放|导出|运行|跑|玩|用)(?:到|在|于)\s*(?:手机|移动端|pc|电脑|桌面端|主机|网页|浏览器)\s*端?上?(?:平台|游戏)?上?(?:吗|么|[？?])", re.I)
STYLE = re.compile(r"(?:手机|主机|网页)[^，。；、/／？?还或]{0,4}(?:风|画质|画风|级|质感)")

REQUEST = re.compile(
    r"先(?:请)?(?:你|您)?(?:确定|敲定|确认|告诉|定(?!为|位|稿|制|义)|选)|(?:请|麻烦)(?:你|您)?(?:先|再|直接)?(?:确定|确认|告诉|说明|提供|给|选|补充|回复|指定|定)"
    r"|(?:告诉|告知|发给|回复|提供给)我|(?:说|讲)(?:一下|下)|让我知道"
    r"|需要(?:先)?(?:你|您)?(?:先|来)?(?:确定|确认|知道|告诉|提供|选|指定|补充|拍板|定)|(?:只|还|就)(?:差|缺|剩)"
    r"|(?:由|等|要)(?:你|您)(?:来|先)?(?:确定|确认|告诉|给|指定|决定|回复|定)|(?:你|您)(?:来|先)(?:定|选|决定|告诉|给)|(?:几|[一两二三四]|\d)个问题"
    r"|\b(?:tell me|let me know|please (?:tell|choose|confirm|specify|provide|pick)|i(?:'ll)? need (?:to know|you to|the|your)|need to know)\b", re.I)
INTERROGATIVE = re.compile(r"吗|呢|哪|什么|是否|要不要|有没有|还是(?!按|用|先|同|走)|怎么|\b(?:which|what|should|do you|does|is it|are you)\b", re.I)
# The clause takes a default, puts the matter off or leaves it open to the person: nobody waits for an answer.
SETTLED = re.compile(r"按(?!哪|你的|您的)|默认|留空|不(?:影响|急|限)|(?<!需)(?<!用)不(?:用|必|需要)|无需|都行|无所谓|我(?:来|会|就|替|帮|先)|随时|已经?(?:记|写|定|选)|再(?:确认|定|说|问|补)|到时"
                     r"|如果|如需|要是|假如|的话|时(?:你|您)?可以|可以(?:直接|顺便|一并|一起|再)*(?:告诉|说|指定|改|在)|可在|有(?:指定|特定|明确|要求)"
                     r"|\b(?:default|assum\w+|unless|if you|you can|later)\b", re.I)
# "已经可以导入 Unity" states a fact, and so does "告诉我风格后就可以导入 Unity", unless the clause asks for the engine or the
# platform itself: "请告诉我目标引擎以便能直接导入".
IMPORTS = re.compile(r"(?:可以?|能)(?:直接)?导入|已经?(?:导入|导出)")
ASKED_FOR = re.compile(r"(?<!导入)(?<!导入目标)(?:引擎|平台)|\b(?:engine|platform)s?\b", re.I)
# "不管用哪个引擎都能导入", "不管用哪个引擎，模型都能导入": the question word asks nothing. Without 都 the clause may still want
# the answer: "不管是 Unity 还是 Unreal，请先告诉我".
WHATEVER = re.compile(r"(?:(?:不管|无论|不论)(?!如何|怎样|怎么样)|有没有)[^，。]*都")
NO_MATTER = re.compile(r"(?:不管|无论|不论)(?!如何|怎样|怎么样)")
# Only states that it is open; it asks once the same clause wants the answer.
OPEN = re.compile(r"没(?:有)?(?:说|写|指定|提|定)|未(?:说明|写|指定|定|提)|还没|\bnot (?:set|given|specified)\b", re.I)
# "……，可以吗？", "……，请先告诉我": says nothing of its own and belongs to the clause before it.
TAIL = re.compile(r"^(?:这样)?(?:可以|行|好|对|没问题|合适|ok|right)(?:吗|么|不)?$"
                  r"|^(?:请|麻烦|需要|等|要)?(?:你|您)?(?:先)?(?:告诉我|确认|定|说|选|指定|补充|回复|给我|说明)(?:一下|下|一声)?(?:吧|哦)?(?:(?:后|了|才|再|就).*)?$|^(?:please )?(?:tell me|let me know|confirm)$", re.I)

PARENTHESIS = re.compile(r"[（(]([^（）()]*)[）)]")
SENTENCE = re.compile(r"[^。！？!?.]*(?:\.(?!\s|$)[^。！？!?.]*)*(?:[。！？!?]+|\.|$)")
CLAUSE = re.compile(r"[，,；;]|——|\s-\s")
ITEM = re.compile(r"^\s*(?:[-*+•·]\s*|\d{1,2}\s*[.)、．]\s*|[（(]\d{1,2}[)）]\s*)")


def classes(text, groups):
    """Which of the engine or platform classes a text names."""
    text = STYLE.sub("", text)
    return {index for index, words in enumerate(groups) if re.search(words, text, re.I)}


def settled(clause):
    if WHATEVER.search(clause) or (NO_MATTER.search(clause) and not REQUEST.search(clause)):
        return True
    if INTERROGATIVE.search(clause):
        return False
    imports = IMPORTS.search(clause)
    if imports and not (REQUEST.search(clause[:imports.start()]) and ASKED_FOR.search(clause)):
        return True
    return bool(SETTLED.search(clause)) or bool(OPEN.search(clause) and not REQUEST.search(clause))


def clauses_of(sentence):
    clauses = []
    for clause in CLAUSE.split(sentence):
        bare = clause.strip(" 。！？!?.：:")
        if clauses and TAIL.match(bare):
            clauses[-1] += clause
        elif bare:
            clauses.append(clause)
    return clauses


def names_target(clause, pattern, groups):
    return bool(pattern.search(STYLE.sub("", clause))) or len(classes(clause, groups)) >= 2


def asked_in_line(line, pattern, groups, wanted=False):
    """The sentences of one line that ask for the target. `wanted`: the line above them already asked ("开工前请确认：")."""
    found = []
    inner = PARENTHESIS.findall(line)
    outer = PARENTHESIS.sub("\ue000", line)
    for sentence in filter(str.strip, SENTENCE.findall(outer)):
        asides = [inner.pop(0) for _ in range(sentence.count("\ue000"))]
        shown = sentence
        for aside in asides:
            shown = shown.replace("\ue000", f"（{aside}）", 1)
            found += asked_in_line(aside, pattern, groups)
        if not (wanted or re.search(r"[？?]", sentence) or REQUEST.search(sentence)):
            continue
        rest = iter(asides)
        for clause in clauses_of(sentence):
            # A parenthesis tells the subject only when it lists the choices: "跑在哪里（手机、PC 还是网页）？".
            lists = [aside for aside in (next(rest) for _ in range(clause.count("\ue000")))
                     if not settled(aside) and len(classes(aside, groups)) >= 2]
            clause = clause.replace("\ue000", " ")
            if not settled(clause) and (lists or names_target(clause, pattern, groups)):
                found.append(shown.strip())
                break
    return found


def asked_in_text(text, pattern, groups):
    """The sentences of a reply that ask the person for the target."""
    found, wanted = [], False
    for line in re.sub(r"[*`_#]{1,3}(?=\S)|(?<=\S)[*`]{1,3}", "", text or "").splitlines():
        if not line.strip():
            continue
        item = ITEM.match(line)
        if not item:
            wanted = False
        found += asked_in_line(line[item.end():] if item else line, pattern, groups, wanted)
        if not item and re.search(r"[：:]\s*$", line):  # its list says what is wanted
            wanted = bool(REQUEST.search(line) or INTERROGATIVE.search(line))
    return found


def is_choice_label(label, groups):
    """Whether an option is one of the choices itself ("手机", "PC / 主机", "Unity"), not a title or a style that contains the word."""
    rest = PARENTHESIS.sub("", label)
    for words in groups:
        rest = re.sub(words, "", rest, flags=re.I)
    return not re.sub(r"(?:engine|平台|游戏|引擎|其他|端|版|上|[\s/／、,，+和与或·\d.])+", "", rest, flags=re.I)


def asked_on_card(card, pattern, groups):
    """The text of a choice card that asks for the target: its question or message does, an option names the target, or the
    options are the engines or platforms themselves. Option descriptions are left out: the Schema's purpose descriptions
    mention engine import, which asks nothing."""
    question, message = str(card.get("question") or ""), str(card.get("message") or "")
    labels = [str(option.get("label") or "") for option in card.get("options") or [] if isinstance(option, dict)]
    choices = [classes(label, groups) for label in labels if classes(label, groups) and is_choice_label(label, groups)]
    generic = re.compile(r"引擎|\bengines?\b", re.I) if groups is ENGINES else pattern
    asked = (any(asked_in_line(line, pattern, groups, wanted=True) for line in question.splitlines())
             or bool(asked_in_text(message, pattern, groups))
             or any(generic.search(label) and pattern.search(label) and not settled(label) for label in labels)
             or (len(choices) >= 2 and len(set().union(*choices)) >= 2))
    return [f"card: {question} {message} options={labels}"] if asked else []


def asked_target(texts, cards, pattern, groups):
    return ([hit for text in texts for hit in asked_in_text(text, pattern, groups)]
            + [hit for card in cards for hit in asked_on_card(card, pattern, groups)])


def asked_engine(texts, cards):
    return asked_target(texts, cards, ENGINE, ENGINES)


def asked_platform(texts, cards):
    return asked_target(texts, cards, PLATFORM, PLATFORMS)
