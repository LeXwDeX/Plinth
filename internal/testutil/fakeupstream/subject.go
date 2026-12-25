package fakeupstream

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What a prompt asks a fake 2D picture to show (#979, #1202).
//
// A real chat model compares the picture with its request. One picture for
// every request made it redraw or change the model ("every part is the same
// grey ellipse"), so nothing after the first 2D step could be sampled. The
// fake therefore reads a few facts out of the prompt with fixed word lists:
// which known thing it names, its colour, the backdrop and the camera view.
// A prompt that names nothing known gets an abstract solid whose shape and
// colour come from the prompt's digest. This is a word match, not
// understanding: it is constructed and stands for no real model's output.

// Views of a subject; the empty view is the front without having been asked.
const (
	ViewFront = "front"
	ViewLeft  = "left"
	ViewBack  = "back"
	ViewRight = "right"
	// ViewPerspective is a three-quarter view with depth (#1429).
	ViewPerspective = "perspective"
)

// pictureScene is what a prompt and a reference picture resolve to: everything
// besides the PictureSpec's size, format and variant that the pixels depend
// on. It is comparable, so prompts that resolve alike share one cached picture.
type pictureScene struct {
	shape string
	// colour is the colour of the subject; anchored says it is read from the
	// reference picture instead (the colour found where the part sits).
	colour   [3]uint8
	anchored bool
	// backdrop is the background colour the prompt names; hasBackdrop is false
	// for the default soft gradient.
	backdrop    [3]uint8
	hasBackdrop bool
	view        string
	// caption is one short word drawn on an abstract solid.
	caption string
	// keep repaints the reference's own subject instead of drawing shape.
	keep bool
	// part asks for one part of the reference, seen from the front, which a flat
	// reference gives itself (partOf). The fields below are how the prompt says
	// which one: whether it names a known thing, a colour and a side of the picture.
	part         bool
	known, named bool
	wanted       [3]uint8
	side         string
	// also is a second part joined to the first ("the head and hair"), or "".
	also string
	// tint picks a colour of a flat reference for a part nothing else is known of.
	tint uint8
	// reference is the digest of the reference picture ("" without one).
	reference string
}

type subjectWord struct {
	shape string
	// words are lower case; an ASCII word matches whole words (and a plural s),
	// anything else matches as a substring.
	words []string
}

// maxPartDistance is how many bytes after a weak "only" a part may stand in a
// prompt that names a camera view.
const maxPartDistance = 32

const (
	shapeCharacter = "character"
	shapeRobot     = "robot"
)

// subjectWords maps the words a prompt uses to a shape of subjectShapes. Chinese
// words that are part of unrelated common words (头 in 一头大象, 包 in 包含) are
// left out on purpose. Where two words start at one place the longer one wins.
var subjectWords = []subjectWord{
	{shapeCharacter, []string{"character", "person", "girl", "boy", "man", "woman", "knight", "warrior", "hero", "heroine", "wizard", "mage", "figure", "figurine", "mannequin", "portrait", "human", "humanoid",
		"角色", "人物", "人偶", "立绘", "女孩", "男孩", "少女", "少年", "女人", "男人", "女性", "男性", "骑士", "战士", "勇士", "法师", "武士", "英雄", "公主", "全身像", "手办"}},
	{shapeRobot, []string{"robot", "mecha", "android", "机器人", "机甲"}},
	{"hat", []string{"hat", "cap", "beret", "crown", "帽", "皇冠", "王冠", "头饰"}},
	{"helmet", []string{"helmet", "头盔"}},
	{"hair", []string{"hair", "hairstyle", "wig", "头发", "发型", "假发", "刘海", "马尾"}},
	{"head", []string{"head", "face", "头部", "头像", "脑袋", "脸部", "面部"}},
	{"mask", []string{"mask", "面具", "面罩"}},
	{"glasses", []string{"glasses", "goggles", "sunglasses", "眼镜", "护目镜"}},
	{"top", []string{"torso", "jacket", "coat", "shirt", "outfit", "armor", "armour", "breastplate", "clothes", "clothing", "vest", "hoodie", "sweater", "躯干", "上衣", "上身", "外套", "衬衫", "衣服", "胸甲", "铠甲", "盔甲", "护甲", "服装", "马甲", "毛衣", "身体"}},
	{"dress", []string{"dress", "skirt", "robe", "gown", "裙", "长袍", "袍子"}},
	{"pants", []string{"pants", "trousers", "shorts", "jeans", "leg", "裤", "腿部", "双腿", "下身"}},
	{"shoe", []string{"shoe", "boot", "sneaker", "footwear", "foot", "feet", "鞋", "靴", "脚部"}},
	{"glove", []string{"glove", "gauntlet", "hands", "hand", "手套", "手部", "手掌", "双手", "护手"}},
	{"arm", []string{"arm", "arms", "sleeve", "手臂", "胳膊", "袖子", "双臂", "护臂"}},
	{"cape", []string{"cape", "cloak", "scarf", "披风", "斗篷", "围巾"}},
	{"belt", []string{"belt", "腰带", "皮带"}},
	{"bag", []string{"backpack", "bag", "satchel", "pouch", "背包", "挎包", "包包", "腰包", "书包", "手提包"}},
	{"sword", []string{"sword", "blade", "knife", "dagger", "katana", "weapon", "剑", "刀", "匕首", "武器"}},
	{"shield", []string{"shield", "盾"}},
	{"staff", []string{"staff", "wand", "spear", "法杖", "权杖", "魔杖", "长矛", "长枪"}},
	{"gun", []string{"gun", "pistol", "rifle", "blaster", "枪"}},
	{"bow", []string{"bow", "crossbow", "弓"}},
	{"axe", []string{"axe", "hatchet", "斧"}},
	{"hammer", []string{"hammer", "mallet", "锤"}},
	{"wings", []string{"wing", "wings", "翅膀", "羽翼", "双翼"}},
	{"tail", []string{"tail", "尾巴"}},
	{"box", []string{"crate", "box", "chest", "cube", "箱", "盒子", "方块", "立方体"}},
	{"stool", []string{"stool", "table", "desk", "凳", "桌"}},
	{"chair", []string{"chair", "sofa", "throne", "椅", "沙发", "王座"}},
	{"elephant", []string{"elephant", "大象", "小象"}},
	{"cat", []string{"cat", "kitten", "猫"}},
	{"dog", []string{"dog", "puppy", "狗", "犬"}},
	{"beast", []string{"horse", "tiger", "lion", "wolf", "fox", "bear", "cow", "deer", "dragon", "animal", "creature", "monster", "马匹", "骏马", "白马", "一匹马", "老虎", "狮子", "狼", "狐狸", "熊", "鹿", "龙", "动物", "怪物"}},
	{"bird", []string{"bird", "chicken", "duck", "owl", "鸟", "小鸡", "鸭", "猫头鹰"}},
	{"fish", []string{"fish", "whale", "shark", "鱼", "鲸"}},
	{"car", []string{"car", "truck", "vehicle", "bus", "汽车", "赛车", "跑车", "卡车", "轿车", "小车", "车辆"}},
	{"house", []string{"house", "building", "cottage", "castle", "hut", "房子", "房屋", "小屋", "木屋", "建筑", "城堡"}},
	{"tree", []string{"tree", "树"}},
	{"flower", []string{"flower", "rose", "花朵", "鲜花", "一朵花", "玫瑰", "向日葵"}},
	{"cup", []string{"cup", "mug", "teapot", "杯", "茶壶"}},
	{"bottle", []string{"bottle", "potion", "vase", "瓶", "药水"}},
	{"book", []string{"book", "书本", "一本书", "魔法书"}},
	{"lamp", []string{"lamp", "lantern", "台灯", "灯笼", "提灯"}},
	{"apple", []string{"apple", "苹果"}},
	{"ball", []string{"ball", "sphere", "planet", "球"}},
	{"star", []string{"star", "星星", "五角星"}},
	{"gem", []string{"gem", "crystal", "diamond", "宝石", "水晶", "钻石"}},
	{"heart", []string{"heart", "爱心", "心形"}},
}

// abstractShapes are what a prompt that names nothing known may get.
var abstractShapes = []string{"ball", "box", "gem", "star", "heart", "hexagon", "cone", "capsule", "cross"}

type colourWord struct {
	rgb   [3]uint8
	words []string
}

var colourWords = []colourWord{
	{[3]uint8{196, 48, 44}, []string{"red", "crimson", "scarlet", "红色", "红"}},
	{[3]uint8{226, 124, 40}, []string{"orange", "橙色", "橘色", "橙", "橘"}},
	{[3]uint8{214, 172, 48}, []string{"yellow", "gold", "golden", "黄色", "金色", "黄"}},
	{[3]uint8{62, 146, 72}, []string{"green", "绿色", "绿"}},
	{[3]uint8{48, 160, 166}, []string{"cyan", "teal", "turquoise", "青色"}},
	{[3]uint8{52, 100, 190}, []string{"blue", "navy", "蓝色", "蓝"}},
	{[3]uint8{128, 74, 172}, []string{"purple", "violet", "紫色", "紫"}},
	{[3]uint8{222, 120, 160}, []string{"pink", "粉色", "粉红色", "粉"}},
	{[3]uint8{130, 86, 52}, []string{"brown", "棕色", "褐色", "棕"}},
	{[3]uint8{48, 48, 54}, []string{"black", "黑色", "黑"}},
	{[3]uint8{204, 202, 196}, []string{"white", "白色", "白"}},
	{[3]uint8{128, 132, 138}, []string{"grey", "gray", "灰色", "灰"}},
	{[3]uint8{164, 172, 184}, []string{"silver", "银色"}},
	{[3]uint8{196, 52, 170}, []string{"magenta", "品红", "洋红"}},
}

// backdropRGB are the colours a backdrop is drawn in where the pure colour is
// what "a white background" or "a green screen" means.
var backdropRGB = map[string][3]uint8{
	"white": {255, 255, 255}, "black": {0, 0, 0}, "green": {0, 255, 0}, "blue": {0, 0, 255}, "magenta": {255, 0, 255},
}

var (
	// negated is what the prompt does not want ("不要身体", "without hair"): it
	// must not name the subject.
	negated = regexp.MustCompile(`(?:不要|不画|不包含|不包括|不含|不带|去掉|去除|移除|没有|\b(?:without|do not|don't|no|exclude|excluding|except|not|never)\b)[^，。；,.;\n]*`)
	// isolates says one part is asked for out of a whole. A bare "separated" is
	// not enough: view prompts say it of fingers and legs. weakIsolates is also
	// said about other things ("show them only as required by the view"), so in a
	// prompt that names a camera view it counts only right before a part.
	isolates     = regexp.MustCompile(`单独|拆件|拆出|拆分|部件|提取|抠出|\b(?:isolated?|extract(?:ed)?|separate (?:\w+ )?(?:part|piece|item|picture|image)s?|standalone|component|single part|body part)\b`)
	weakIsolates = regexp.MustCompile(`只画|只绘制|只保留|只要|只生成|仅画|仅绘制|仅保留|仅生成|仅|\b(?:only|just)\b`)
	// limitsEdit is "only" said of a change to the picture ("only change the
	// lighting", "仅修改颜色"), which asks for no single part.
	limitsEdit = regexp.MustCompile(`(?:只要|只需要?|只|仅)(?:把|将|修改|更改|改|调整|替换|换|添加|增加|加)|\b(?:only|just) (?:change|modify|adjust|edit|replace|recolou?r|make|update|add)\b|\b(?:change|modify|adjust|edit|replace|recolou?r|update) (?:only|just)\b`)
	// asksForWhole matches right after an isolating word that takes the subject as
	// a whole ("只保留主体", "keep only the subject"), so nothing is taken out of
	// it. "只画徽章，主体居中" still asks for a part.
	asksForWhole = regexp.MustCompile(`^(?:画面|图片|图中|参考图|中|里|的)*主体|^ (?:the|this) (?:main )?subject\b`)
	noText       = regexp.MustCompile(`无文字|不要文字|没有文字|不要.{0,12}文字|\b(?:no|without|do not add|don't add|not add)\b[^.\n]*\b(?:text|captions?|labels?|words|letters|watermarks?)\b`)
	otherViews   = regexp.MustCompile(`\b(left|right|back|rear|side)(?:[- ]side)?[- ]view\b|(左视|左侧视|左侧面|侧视|侧面|右视|右侧视|右侧面|背视|后视|背面)`)
	perspective  = regexp.MustCompile(`\bperspective view\b|透视图|透视视图`)
	frontView    = regexp.MustCompile(`\bfront(?:al)?[- ]view\b|正视|正面`)
	// fakeMarker is a control marker for the fake itself ([[fake:...]]).
	fakeMarker = regexp.MustCompile(`\[\[[^\]]*\]\]`)
	// onBackdrop is a stock phrase about the background, not a part of a whole.
	onBackdrop = regexp.MustCompile(`\bisolated (?:on|against|over)\b`)
	hexColour  = regexp.MustCompile(`#[0-9a-f]{6}\b`)
	// backdropAfter follows a colour that belongs to the background ("white
	// background", "白色纯色底"), backdropBefore precedes one ("背景为白色").
	backdropAfter  = regexp.MustCompile(`^(?:\s|色|的|纯|solid|plain|uniform|flat|seamless|studio|chroma[- ]?key|key)*(?:背景|底|幕|background|backdrop|screen)`)
	backdropBefore = regexp.MustCompile(`(?:背景|底色|background|backdrop)(?:\s|[:：(（]|是|为|用|采用|颜色|色|纯|solid|plain|uniform|flat|pure|is|of|in|colou?r)*$`)
	asciiWord      = regexp.MustCompile(`[a-z]{3,}`)
)

// captionStops are the words that say how to draw, not what.
var captionStops = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`the and for with from into onto this that these those one two three single
		draw make create generate render design paint show give please want need picture image photo view front back left right side
		background backdrop plain uniform solid clean simple style styled concept art game asset prop product high quality detailed
		detail realistic cartoon stylized lighting light soft neutral white black red blue green yellow orange purple pink brown grey gray
		center centered full body studio shot reference same keep original color colour colors colours transparent fake edit change
		its his her their our your very more new old big small large cute beautiful`) {
		captionStops[word] = true
	}
}

type wordHit struct {
	at, end int
	index   int
}

// findWord is the first place word stands in text at or after from, or -1. An
// ASCII word must not touch other letters, apart from a plural s.
func findWord(text, word string, from int) (int, int) {
	for from <= len(text) {
		offset := strings.Index(text[from:], word)
		if offset < 0 {
			return -1, -1
		}
		at := from + offset
		end := at + len(word)
		if word[0] >= utf8.RuneSelf {
			return at, end
		}
		letter := func(index int) bool {
			return index >= 0 && index < len(text) && text[index] >= 'a' && text[index] <= 'z'
		}
		if letter(end) && text[end] == 's' {
			end++
		}
		// "hand-painted" and "top-down" are not a hand and a top.
		if !letter(at-1) && !letter(end) && !(end+1 < len(text) && text[end] == '-' && letter(end+1)) {
			return at, end
		}
		from = at + len(word)
	}
	return -1, -1
}

// firstSubject is the earliest known subject word at or after from (the longest
// of the words that start there); with characters false, character words are
// passed over.
func firstSubject(text string, from int, characters bool) (wordHit, bool) {
	best, found := wordHit{}, false
	for index, entry := range subjectWords {
		if !characters && entry.shape == shapeCharacter {
			continue
		}
		for _, word := range entry.words {
			at, end := findWord(text, word, from)
			if at < 0 || (found && (at > best.at || (at == best.at && end <= best.end))) {
				continue
			}
			best, found = wordHit{at, end, index}, true
		}
	}
	return best, found
}

// subjectOf names the shape a prompt asks for, and where it names it. A
// character wins over what it wears or holds ("a knight with a sword") unless
// the prompt asks for a part of it ("the knight's sword", "只画角色的帽子").
func subjectOf(text string, isolated bool, isolatedAt int) (string, wordHit, bool) {
	if isolated {
		for _, from := range []int{isolatedAt, 0} {
			if hit, ok := firstSubject(text, from, false); ok {
				return subjectWords[hit.index].shape, hit, true
			}
		}
	}
	first, ok := firstSubject(text, 0, true)
	if !ok {
		return "", wordHit{}, false
	}
	character := first
	for from := first.end; subjectWords[character.index].shape != shapeCharacter; {
		next, more := firstSubject(text, from, true)
		if !more {
			return subjectWords[first.index].shape, first, true
		}
		character, from = next, next.end
	}
	rest := text[character.end:]
	if strings.HasPrefix(rest, "的") || strings.HasPrefix(rest, "'s ") || strings.HasPrefix(rest, "’s ") {
		if part, more := firstSubject(text, character.end, false); more && part.at-character.end <= 24 {
			return subjectWords[part.index].shape, part, true
		}
	}
	return shapeCharacter, character, true
}

// coloursOf reads the colour nearest to the subject word (near < 0: the first
// one), where it stands (-1: the prompt names none), and the colour of the
// backdrop.
func coloursOf(text string, near int) (subject [3]uint8, subjectAt int, backdrop [3]uint8, hasBackdrop bool) {
	distance := 0
	subjectAt = -1
	type colourHit struct {
		at, end   int
		rgb, pure [3]uint8
	}
	var found []colourHit
	note := func(at, end int, rgb, pure [3]uint8) {
		if backdropAfter.MatchString(text[end:]) || backdropBefore.MatchString(text[:at]) {
			if !hasBackdrop {
				backdrop, hasBackdrop = pure, true
			}
			return
		}
		away := at
		if near >= 0 {
			away = near - at
			if away < 0 {
				away = 2 * -away // a colour usually stands before its noun
			}
		}
		if subjectAt < 0 || away < distance {
			subject, subjectAt, distance = rgb, at, away
		}
	}
	for _, entry := range colourWords {
		pure, named := backdropRGB[entry.words[0]]
		if !named {
			pure = entry.rgb
		}
		for _, word := range entry.words {
			for from := 0; ; {
				at, end := findWord(text, word, from)
				if at < 0 {
					break
				}
				found = append(found, colourHit{at, end, entry.rgb, pure})
				from = end
			}
		}
	}
	for _, place := range hexColour.FindAllStringIndex(text, -1) {
		value, _ := strconv.ParseUint(text[place[0]+1:place[1]], 16, 32)
		rgb := [3]uint8{uint8(value >> 16), uint8(value >> 8), uint8(value)}
		found = append(found, colourHit{place[0], place[1], rgb, rgb})
	}
	for _, hit := range found {
		// 红 inside 品红 or 粉红色 is not a red of its own.
		if !slices.ContainsFunc(found, func(other colourHit) bool {
			return other.at <= hit.at && other.end >= hit.end && other.end-other.at > hit.end-hit.at
		}) {
			note(hit.at, hit.end, hit.rgb, hit.pure)
		}
	}
	return subject, subjectAt, backdrop, hasBackdrop
}

// viewOf is the camera view a prompt asks for. The view prompts of a view set
// also mention the front view they start from, so one other view wins over the
// front; a prompt that lists several other views asks for none of them. A
// perspective view names the views it is made from, so it wins over them all.
func viewOf(text string) string {
	names := map[string]string{"left": ViewLeft, "side": ViewLeft, "right": ViewRight, "back": ViewBack, "rear": ViewBack,
		"左视": ViewLeft, "左侧视": ViewLeft, "左侧面": ViewLeft, "侧视": ViewLeft, "侧面": ViewLeft,
		"右视": ViewRight, "右侧视": ViewRight, "右侧面": ViewRight, "背视": ViewBack, "后视": ViewBack, "背面": ViewBack}
	if perspective.MatchString(text) {
		return ViewPerspective
	}
	view := ""
	for _, match := range otherViews.FindAllStringSubmatch(text, -1) {
		found := names[match[1]+match[2]]
		if view != "" && view != found {
			return ""
		}
		view = found
	}
	if view == "" && frontView.MatchString(text) {
		view = ViewFront
	}
	return view
}

// sceneOf resolves a PictureSpec's prompt, view and reference picture.
func sceneOf(spec PictureSpec) pictureScene {
	raw := strings.ToLower(fakeMarker.ReplaceAllString(spec.Prompt, " "))
	blank := func(match string) string { return strings.Repeat(" ", len(match)) }
	text := onBackdrop.ReplaceAllStringFunc(negated.ReplaceAllStringFunc(raw, blank), blank)
	scene := pictureScene{view: spec.View}
	if scene.view == "" {
		scene.view = viewOf(text)
	}
	place := isolates.FindStringIndex(text)
	if place == nil {
		place = weakIsolates.FindStringIndex(limitsEdit.ReplaceAllStringFunc(text, blank))
		if place != nil && scene.view != "" {
			// "Only the hat, front view" asks for a part; an "only" with no part
			// right after it belongs to the view.
			if hit, ok := firstSubject(text, place[1], false); !ok || hit.at-place[1] > maxPartDistance {
				place = nil
			}
		}
	}
	isolatedAt := 0
	if place != nil {
		isolatedAt = place[1]
	}
	if spec.Reference != "" {
		sum := sha256.Sum256([]byte(spec.Reference))
		scene.reference = hex.EncodeToString(sum[:])
	}
	original := text
	if place != nil && scene.reference != "" {
		text = withoutPlaces(oneLimb.Replace(text), isolatedAt)
	}
	shape, hit, known := subjectOf(text, place != nil, isolatedAt)
	near := -1
	if known {
		near = hit.at
	}
	colour, colourAt, backdrop, hasBackdrop := coloursOf(text, near)
	coloured, named := colourAt >= 0, colour
	if place != nil && scene.reference != "" && shape == shapeCharacter && coloured && belongsToFigure(text, isolatedAt, hit, colourAt) {
		known = false
	}
	scene.backdrop, scene.hasBackdrop = backdrop, hasBackdrop
	digest := sha256.Sum256([]byte(strings.Join(strings.Fields(raw), " ") + scene.reference))
	pick := func(at, n int) int { return int(binary.BigEndian.Uint32(digest[at:]) % uint32(n)) }
	if !known {
		shape = abstractShapes[pick(0, len(abstractShapes))]
		colour = colourWords[pick(4, 9)].rgb // the coloured ones, not black, white or grey
		if scene.caption = captionOf(text); noText.MatchString(raw) {
			scene.caption = ""
		}
	}
	scene.shape = shape
	// An edit, a restyle or another view shows the reference's own subject, and
	// so does "only the character" or "only the subject", which names no part of
	// it; the shape is then only for a reference that cannot be read.
	scene.keep = scene.reference != "" && (place == nil || shape == shapeCharacter || (!known && asksForWhole.MatchString(text[isolatedAt:])))
	switch {
	case scene.reference != "" && !scene.keep && !(known && coloured):
		scene.anchored = true
	case !known, coloured:
	default:
		colour = subjectShapes[shape].colour
	}
	scene.colour = colour
	// The angle of a view is the drawing's to show, so a part seen from another
	// side, and the answers whose view the endpoint fixes, stay drawn things.
	if scene.reference != "" && !scene.keep && spec.View == "" && (scene.view == "" || scene.view == ViewFront) {
		scene.part, scene.known, scene.named = true, known, coloured
		scene.side = sideOf(original, near)
		if known {
			scene.also = joinedPart(text, hit.end)
		}
		scene.tint = digest[8]
		if coloured && text[colourAt] == '#' {
			scene.wanted = named
		} else if coloured {
			scene.wanted = shadeOf(named, text[:colourAt])
		}
	}
	return scene
}

// belongsToFigure reports whether an isolating prompt names the figure only to
// say where a coloured thing with no known name is ("only the dark red bar at
// the left of the character", "只画角色左侧的红色长条"), so it asks for that
// thing and not for the figure.
func belongsToFigure(text string, isolatedAt int, figure wordHit, colourAt int) bool {
	if colourAt < figure.at {
		return colourAt >= isolatedAt && beforeFigure.MatchString(text[:figure.at]) && !rendition.MatchString(text[colourAt:figure.at])
	}
	return colourAt >= figure.end && colourAt-figure.end <= maxSideDistance && afterFigure.MatchString(text[figure.end:]) &&
		!renditionAfter.MatchString(text[colourAt:])
}

// joinedPart is the head, hair or torso that directly follows another part
// ("the head and hair", "头部和头发"); "" when none does.
func joinedPart(text string, end int) string {
	joint := partJoint.FindString(text[end:])
	if joint == "" {
		return ""
	}
	next, ok := firstSubject(text, end+len(joint), false)
	if !ok || next.at != end+len(joint) {
		return ""
	}
	switch shape := subjectWords[next.index].shape; shape {
	case "hair", "head", "top":
		return shape
	}
	return ""
}

var (
	beforeFigure = regexp.MustCompile(`\b(?:of|on|beside|behind|by|near|next to) (?:the|this|a) (?:\w+ )?$`)
	afterFigure  = regexp.MustCompile(`^(?:'s |’s |的|左|右|手里|手中|手上|身边|身旁|身后|旁边|背后)`)
	// rendition is the figure itself in another manner ("a grey line drawing of
	// the character", "角色的红色版本"), no thing beside it.
	rendition      = regexp.MustCompile(`\b(?:drawing|line ?art|sketch|silhouette|outline|version|copy|sticker|picture|image)\b`)
	renditionAfter = regexp.MustCompile(`^(?:[a-z]+|\p{Han}{1,2}?)[ -]?(?:的)?(?:版|剪影|线稿|轮廓|素描|贴纸|(?:line )?drawing\b|line ?art\b|sketch\b|silhouette\b|outline\b|version\b)`)
	partJoint      = regexp.MustCompile(`^(?:\s*(?:和|与|及|以及|连同|、|/|\+|&)\s*|\s+(?:and|with)\s+)(?:the\s+)?`)
)

// oneLimb turns the words for one arm or leg into the words of subjectWords
// (they are as long); sideOf reads which one from the prompt as it was.
var oneLimb = strings.NewReplacer("左臂", "手臂", "右臂", "手臂", "左腿", "双腿", "右腿", "双腿")

// besidePart matches a part that only says where the wanted thing is ("躯干左侧的
// 红色长条", "the red bar to the left of the torso"); the groups hold the part.
var besidePart = regexp.MustCompile(`(头部|脸部|面部|躯干|上衣|上身|衣服|外套|身体|手臂|双臂|双腿|腿部)的?(?:最?[左右外上下两][侧边方]|旁)` +
	`|\b(?:(?:left|right|top|side|outside) of|beside|behind|next to|near|above|below) (?:the |his |her |its )?(?:\w+['’]s )?(head|face|hair|torso|shirt|jacket|(?:left |right )?(?:arm|leg)s?)\b`)

// withoutPlaces blanks such parts after the isolating word, as long as another
// part or a colour is left to say what is wanted.
func withoutPlaces(text string, isolatedAt int) string {
	rest := []byte(text)
	for _, match := range besidePart.FindAllStringSubmatchIndex(text, -1) {
		for group := 2; group < len(match); group += 2 {
			if match[group] >= isolatedAt {
				copy(rest[match[group]:], strings.Repeat(" ", match[group+1]-match[group]))
			}
		}
	}
	out := string(rest)
	if _, ok := firstSubject(out, isolatedAt, false); ok {
		return out
	}
	if _, colourAt, _, _ := coloursOf(out, -1); colourAt >= isolatedAt {
		return out
	}
	return text
}

var (
	pictureSide = regexp.MustCompile(`(?:画面|图中|图片|原图|参考图)的?(左|右)|\b(left|right)(?:[- ]hand)? (?:side|edge|part) of the (?:picture|image|canvas|frame|reference)\b`)
	eitherSide  = regexp.MustCompile(`左|右|\b(?:left|right)\b`)
	// noSide are the words that name no one side ("左右对称", "right angles").
	noSide    = regexp.MustCompile(`左右|\bright(?:[- ]angle[sd]?| (?:proportion|colou?r|size|shape|scale|style|place)s?)\b`)
	sideNames = map[string]string{"左": ViewLeft, "left": ViewLeft, "右": ViewRight, "right": ViewRight}
	darker    = regexp.MustCompile(`(?:深|暗|\b(?:dark|deep)[- ])$`)
	lighter   = regexp.MustCompile(`(?:浅|淡|\b(?:light|pale)[- ])$`)
)

// maxSideDistance is how many bytes from the subject word its side may stand.
const maxSideDistance = 24

// sideOf is the side of the picture a part is on: the one the prompt says of the
// picture, or the one it says right by the part. A prompt that names both sides
// there means both, and one that names no known part (near < 0) is read as a
// whole.
func sideOf(text string, near int) string {
	if match := pictureSide.FindStringSubmatch(text); match != nil {
		return sideNames[match[1]+match[2]]
	}
	text = noSide.ReplaceAllStringFunc(text, func(match string) string { return strings.Repeat(" ", len(match)) })
	side := ""
	for _, place := range eitherSide.FindAllStringIndex(text, -1) {
		if near >= 0 && (place[1] < near-maxSideDistance || place[0] > near+maxSideDistance) {
			continue
		}
		found := sideNames[text[place[0]:place[1]]]
		if side != "" && side != found {
			return ""
		}
		side = found
	}
	return side
}

// shadeOf is a named colour as the word before it changes it ("暗红", "light
// grey"); before is the prompt up to the colour.
func shadeOf(rgb [3]uint8, before string) [3]uint8 {
	for channel, value := range rgb {
		switch {
		case darker.MatchString(before):
			rgb[channel] = uint8(float64(value) * 0.6)
		case lighter.MatchString(before):
			rgb[channel] = uint8(float64(value) + 0.45*(255-float64(value)))
		}
	}
	return rgb
}

// captionOf is the first word of a prompt that may say what it is about, in
// capitals; "" when the prompt has none in Latin letters.
func captionOf(text string) string {
	words := asciiWord.FindAllString(text, -1)
	index := slices.IndexFunc(words, func(word string) bool { return !captionStops[word] && len(word) <= 10 })
	if index < 0 {
		return ""
	}
	return strings.ToUpper(words[index])
}
