package modelimport

import (
	"context"
	"math"
	"strconv"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// reader turns a glTF document into the canonical static model. It is the one
// place that decides what "static" means for a file with motion: a skinned
// mesh is baked once into its stored rest pose, then skeletons, animations,
// morph targets, cameras and extension effects are left out. The result is
// written by outModel.glb and checked by static-glb-v1 before it is reported.
type reader struct {
	ctx        context.Context
	doc        *gDoc
	buffers    [][]byte
	policy     modelinput.Policy
	meter      *meter
	elementCap int64

	model   *outModel
	notices map[string]bool

	parsed      map[int]*parsedMaterial
	plans       map[string]materialPlan
	textures    map[int]int
	textureKeys map[[2]int]int
	samplers    map[int]int
	images      map[int]int

	world     []mat4
	meshCache map[int]int
	vertices  int64
	triangles int64
	hasMotion bool
}

func (r *reader) notice(code string) { r.notices[code] = true }

// noteExtensions applies the extension table to one object's extensions: a
// known stripped or converted extension raises its notice, an unknown optional
// one is stripped with the notice of where it sat (appearance for a material
// or texture, features elsewhere).
func (r *reader) noteExtensions(appearance bool, extensions gExtensions) error {
	for name := range extensions {
		rule, known := knownExtensions[name]
		switch {
		case known:
			if rule.notice != "" {
				r.notice(rule.notice)
			}
		case appearance:
			r.notice(NoticeSimplifiedAppearance)
		default:
			r.notice(NoticeIgnoredFeatures)
		}
	}
	return nil
}

// checkRequired refuses what the file cannot be read without: compression, and
// any extension the importer has no rule for. loadDocument runs it before any
// buffer is resolved, so a compressed file is refused by its own reason and not
// as broken (a meshopt file's fallback buffer holds no bytes).
func checkRequired(doc *gDoc) error {
	for _, name := range doc.ExtensionsRequired {
		rule, known := knownExtensions[name]
		switch {
		case !known:
			return refuse("required_extension", extensionArg(name), nil)
		case rule.action == extReject:
			return refuse(rule.reason, "", nil)
		}
	}
	return nil
}

func (r *reader) localMatrix(node gNode) (mat4, error) {
	if node.Matrix != nil {
		if len(node.Matrix) != 16 {
			return mat4{}, refuse("corrupt", "", nil)
		}
		var m mat4
		copy(m[:], node.Matrix)
		if !m.finite() {
			return mat4{}, refuse("corrupt", "", nil)
		}
		return m, nil
	}
	t, q, s := [3]float64{}, [4]float64{0, 0, 0, 1}, [3]float64{1, 1, 1}
	for _, field := range []struct {
		source []float64
		length int
		dest   []float64
	}{{node.Translation, 3, t[:]}, {node.Rotation, 4, q[:]}, {node.Scale, 3, s[:]}} {
		if field.source == nil {
			continue
		}
		if len(field.source) != field.length {
			return mat4{}, refuse("corrupt", "", nil)
		}
		copy(field.dest, field.source)
	}
	m := fromTRS(t, q, s)
	if !m.finite() {
		return mat4{}, refuse("corrupt", "", nil)
	}
	return m, nil
}

// computeWorld fills the world matrix of every node reachable from a root and
// checks that the node graph is a forest.
func (r *reader) computeWorld() ([]int, error) {
	n := len(r.doc.Nodes)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = -1
	}
	for i, node := range r.doc.Nodes {
		for _, child := range node.Children {
			if child < 0 || child >= n || child == i || parent[child] != -1 {
				return nil, refuse("corrupt", "", nil)
			}
			parent[child] = i
		}
	}
	local := make([]mat4, n)
	for i, node := range r.doc.Nodes {
		m, err := r.localMatrix(node)
		if err != nil {
			return nil, err
		}
		local[i] = m
	}
	r.world = make([]mat4, n)
	visited := make([]bool, n)
	var roots []int
	for root := 0; root < n; root++ {
		if parent[root] != -1 {
			continue
		}
		roots = append(roots, root)
		stack := []int{root}
		r.world[root] = local[root]
		for len(stack) > 0 {
			node := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if err := r.meter.spend(1); err != nil {
				return nil, err
			}
			visited[node] = true
			for _, child := range r.doc.Nodes[node].Children {
				r.world[child] = r.world[node].mul(local[child])
				stack = append(stack, child)
			}
		}
	}
	for _, seen := range visited {
		if !seen {
			// Every node left over sits on a cycle.
			return nil, refuse("corrupt", "", nil)
		}
	}
	return roots, nil
}

type pending struct{ in, out int }

func (r *reader) build() (*outModel, error) {
	doc := r.doc
	if len(doc.Nodes) == 0 || len(doc.Meshes) == 0 {
		return nil, refuse("no_geometry", "", nil)
	}
	roots, err := r.computeWorld()
	if err != nil {
		return nil, err
	}
	if len(doc.Scenes) > 0 {
		selected := 0
		if doc.Scene != nil {
			selected = *doc.Scene
		}
		if selected < 0 || selected >= len(doc.Scenes) {
			return nil, refuse("corrupt", "", nil)
		}
		roots = doc.Scenes[selected].Nodes
		if err := r.noteExtensions(false, doc.Scenes[selected].Extensions); err != nil {
			return nil, err
		}
	}
	if err := r.noteExtensions(false, doc.Extensions); err != nil {
		return nil, err
	}
	r.hasMotion = len(doc.Skins) > 0 || len(doc.Animations) > 0
	if len(doc.Cameras) > 0 {
		r.notice(NoticeIgnoredFeatures)
	}
	seen := make([]bool, len(doc.Nodes))
	var stack []pending
	push := func(in, parentOut int) error {
		if in < 0 || in >= len(doc.Nodes) || seen[in] {
			return refuse("corrupt", "", nil)
		}
		seen[in] = true
		node := doc.Nodes[in]
		out := identityNode()
		out.mesh = -1
		var err error
		if node.Matrix != nil {
			var m mat4
			copy(m[:], node.Matrix)
			var ok bool
			if out.translation, out.rotation, out.scale, ok = m.decompose(); !ok {
				return refuse("unsupported_transform", "", nil)
			}
		} else {
			if node.Translation != nil {
				copy(out.translation[:], node.Translation)
			}
			if node.Rotation != nil {
				copy(out.rotation[:], node.Rotation)
				out.rotation = normalizeQuat(out.rotation)
			}
			if node.Scale != nil {
				copy(out.scale[:], node.Scale)
			}
		}
		if node.Camera != nil || len(node.Weights) > 0 {
			r.notice(NoticeIgnoredFeatures)
		}
		if err := r.noteExtensions(false, node.Extensions); err != nil {
			return err
		}
		if node.Mesh != nil {
			if out.mesh, err = r.meshFor(in, node); err != nil {
				return err
			}
		}
		if node.Skin != nil {
			r.hasMotion = true
		}
		r.model.nodes = append(r.model.nodes, out)
		index := len(r.model.nodes) - 1
		if parentOut >= 0 {
			r.model.nodes[parentOut].children = append(r.model.nodes[parentOut].children, index)
		}
		stack = append(stack, pending{in: in, out: index})
		return nil
	}
	for _, root := range roots {
		if err := push(root, -1); err != nil {
			return nil, err
		}
		r.model.roots = append(r.model.roots, len(r.model.nodes)-1)
		for len(stack) > 0 {
			item := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, child := range doc.Nodes[item.in].Children {
				if err := push(child, item.out); err != nil {
					return nil, err
				}
			}
		}
	}
	if r.hasMotion {
		r.notice(NoticeIgnoredMotion)
	}
	r.prune()
	if len(r.model.roots) == 0 {
		return nil, refuse("no_geometry", "", nil)
	}
	return r.model, nil
}

// prune drops every node that has no mesh in it or below it: the bones of a
// skeleton, cameras, lights and empty groups. The static profile only needs
// the nodes that place geometry.
func (r *reader) prune() {
	nodes := r.model.nodes
	keep := make([]bool, len(nodes))
	for i := len(nodes) - 1; i >= 0; i-- {
		keep[i] = nodes[i].mesh >= 0
		for _, child := range nodes[i].children {
			keep[i] = keep[i] || keep[child]
		}
	}
	remap := make([]int, len(nodes))
	var kept []outNode
	for i, node := range nodes {
		if !keep[i] {
			remap[i] = -1
			continue
		}
		remap[i] = len(kept)
		kept = append(kept, node)
	}
	for i := range kept {
		var children []int
		for _, child := range kept[i].children {
			if remap[child] >= 0 {
				children = append(children, remap[child])
			}
		}
		kept[i].children = children
	}
	var roots []int
	for _, root := range r.model.roots {
		if remap[root] >= 0 {
			roots = append(roots, remap[root])
		}
	}
	r.model.nodes, r.model.roots = kept, roots
}

// meshFor converts the mesh of a node. An unskinned mesh is shared by every
// node that uses it; a skinned one is baked per node, because its vertices
// already carry that node's skeleton pose.
func (r *reader) meshFor(nodeIndex int, node gNode) (int, error) {
	mesh := *node.Mesh
	if mesh < 0 || mesh >= len(r.doc.Meshes) {
		return -1, refuse("corrupt", "", nil)
	}
	source := r.doc.Meshes[mesh]
	if err := r.noteExtensions(false, source.Extensions); err != nil {
		return -1, err
	}
	var skin *skinPose
	if node.Skin != nil {
		var err error
		if skin, err = r.skinPose(nodeIndex, *node.Skin); err != nil {
			return -1, err
		}
	}
	if skin == nil {
		if cached, found := r.meshCache[mesh]; found {
			return cached, nil
		}
	}
	var out outMesh
	for _, p := range source.Primitives {
		primitive, keep, err := r.primitive(p, skin)
		if err != nil {
			return -1, err
		}
		if keep {
			out.primitives = append(out.primitives, primitive)
		}
	}
	if len(source.Weights) > 0 {
		r.notice(NoticeIgnoredFeatures)
	}
	if len(out.primitives) == 0 {
		if skin == nil {
			r.meshCache[mesh] = -1
		}
		return -1, nil
	}
	r.model.meshes = append(r.model.meshes, out)
	index := len(r.model.meshes) - 1
	if skin == nil {
		r.meshCache[mesh] = index
	}
	return index, nil
}

func (r *reader) primitive(p gPrimitive, skin *skinPose) (primitive, bool, error) {
	if err := r.noteExtensions(false, p.Extensions); err != nil {
		return primitive{}, false, err
	}
	mode := 4
	if p.Mode != nil {
		mode = *p.Mode
	}
	if mode < 0 || mode > 6 {
		return primitive{}, false, refuse("corrupt", "", nil)
	}
	if mode < 4 {
		// Points and lines are not surfaces.
		r.notice(NoticeIgnoredFeatures)
		return primitive{}, false, nil
	}
	if len(p.Targets) > 0 {
		r.notice(NoticeIgnoredFeatures)
	}
	positionIndex, has := p.Attributes["POSITION"]
	if !has {
		return primitive{}, false, nil
	}
	if _, draco := p.Extensions["KHR_draco_mesh_compression"]; draco {
		// Compressed geometry may have an uncompressed fallback; without a
		// bufferView there is none.
		if position := r.doc.Accessors; positionIndex < 0 || positionIndex >= len(position) || position[positionIndex].BufferView == nil {
			return primitive{}, false, refuse("draco", "", nil)
		}
	}
	// The vertex limit is checked on the declared count before the accessor is
	// decoded, so an over-limit primitive never allocates its positions.
	if positionIndex >= 0 && positionIndex < len(r.doc.Accessors) && int64(r.doc.Accessors[positionIndex].Count) > r.policy.Limits.MaxVertices-r.vertices {
		return primitive{}, false, refuse("limit_geometry", "", nil)
	}
	raw, err := r.accessor(positionIndex)
	if err != nil {
		return primitive{}, false, err
	}
	positions, err := raw.vec3()
	if err != nil {
		return primitive{}, false, err
	}
	r.vertices += int64(len(positions))
	if r.vertices > r.policy.Limits.MaxVertices {
		return primitive{}, false, refuse("limit_geometry", "", nil)
	}
	out := primitive{positions: positions, material: -1}
	if index, ok := p.Attributes["NORMAL"]; ok {
		d, err := r.accessor(index)
		if err != nil {
			return primitive{}, false, err
		}
		if out.normals, err = d.vec3(); err != nil || len(out.normals) != len(positions) {
			return primitive{}, false, refuse("corrupt", "", err)
		}
	}
	if index, ok := p.Attributes["TANGENT"]; ok {
		d, err := r.accessor(index)
		if err != nil {
			return primitive{}, false, err
		}
		if out.tangents, err = d.vec4(); err != nil || len(out.tangents) != len(positions) {
			return primitive{}, false, refuse("corrupt", "", err)
		}
	}
	for set := 0; ; set++ {
		index, ok := p.Attributes["COLOR_"+strconv.Itoa(set)]
		if !ok {
			break
		}
		d, err := r.accessor(index)
		if err != nil {
			return primitive{}, false, err
		}
		if d.count != len(positions) || (d.comps != 3 && d.comps != 4) {
			return primitive{}, false, refuse("corrupt", "", nil)
		}
		colors := make([][4]float32, d.count)
		for i := range colors {
			colors[i] = [4]float32{1, 1, 1, 1}
			for j := 0; j < d.comps; j++ {
				colors[i][j] = float32(unit(float64(d.values[i*d.comps+j])))
			}
		}
		out.colors = append(out.colors, colors)
		out.colorAlpha = append(out.colorAlpha, d.comps == 4)
	}
	// Triangle list.
	var indices []uint32
	if p.Indices != nil {
		d, err := r.accessor(*p.Indices)
		if err != nil {
			return primitive{}, false, err
		}
		if indices, err = d.scalars(); err != nil {
			return primitive{}, false, err
		}
	} else {
		indices = make([]uint32, len(positions))
		for i := range indices {
			indices[i] = uint32(i)
		}
	}
	for _, index := range indices {
		if int(index) >= len(positions) {
			return primitive{}, false, refuse("corrupt", "", nil)
		}
	}
	if mode != 4 && len(indices) > 2 && r.triangles+int64(len(indices)-2) > r.policy.Limits.MaxTriangles {
		// A strip or fan expands to len-2 triangles (three indices each): the
		// limit is checked before the list is built, so a small file of byte
		// indices cannot make the expansion allocate past it.
		return primitive{}, false, refuse("limit_geometry", "", nil)
	}
	switch mode {
	case 4:
		if len(indices)%3 != 0 {
			return primitive{}, false, refuse("corrupt", "", nil)
		}
	case 5:
		list := make([]uint32, 0, 3*max(len(indices)-2, 0))
		for i := 0; i+2 < len(indices); i++ {
			if i%2 == 0 {
				list = append(list, indices[i], indices[i+1], indices[i+2])
			} else {
				list = append(list, indices[i+1], indices[i], indices[i+2])
			}
		}
		indices = list
	case 6:
		list := make([]uint32, 0, 3*max(len(indices)-2, 0))
		for i := 1; i+1 < len(indices); i++ {
			list = append(list, indices[0], indices[i], indices[i+1])
		}
		indices = list
	}
	if len(indices) < 3 {
		return primitive{}, false, nil
	}
	r.triangles += int64(len(indices) / 3)
	if r.triangles > r.policy.Limits.MaxTriangles {
		return primitive{}, false, refuse("limit_geometry", "", nil)
	}
	if err := r.meter.spend(int64(len(indices))); err != nil {
		return primitive{}, false, err
	}
	out.indices = indices
	if skin != nil {
		mirrored, err := r.bake(&out, p, skin)
		if err != nil {
			return primitive{}, false, err
		}
		if mirrored {
			// A mirroring pose reverses the winding of every triangle and the
			// handedness of the tangent frame (bitangent = w * cross(N, T)).
			for i := 0; i+2 < len(out.indices); i += 3 {
				out.indices[i+1], out.indices[i+2] = out.indices[i+2], out.indices[i+1]
			}
			for i := range out.tangents {
				out.tangents[i][3] = -out.tangents[i][3]
			}
		}
	}
	// Normals and tangents are made unit length; a normal that cannot be
	// normalized (zero) drops the attribute rather than the model.
	if len(out.normals) > 0 && !unitNormals(out.normals) {
		out.normals, out.tangents = nil, nil
	}
	if len(out.tangents) > 0 {
		for i, t := range out.tangents {
			x, y, z := float64(t[0]), float64(t[1]), float64(t[2])
			length := math.Sqrt(x*x + y*y + z*z)
			if !(length > 1e-12) || math.IsInf(length, 0) {
				out.tangents = nil
				break
			}
			w := float32(1)
			if t[3] < 0 {
				w = -1
			}
			out.tangents[i] = [4]float32{float32(x / length), float32(y / length), float32(z / length), w}
		}
	}
	index := -1
	if p.Material != nil {
		index = *p.Material
	}
	plan, err := r.materialFor(index, func(set int) bool {
		_, present := p.Attributes["TEXCOORD_"+strconv.Itoa(set)]
		return present
	})
	if err != nil {
		return primitive{}, false, err
	}
	out.material = plan.material
	sets := plan.uvs
	if len(sets) == 0 {
		if _, present := p.Attributes["TEXCOORD_0"]; present {
			sets = []uvSource{{set: 0}}
		}
	}
	for _, source := range sets {
		d, err := r.accessor(p.Attributes["TEXCOORD_"+strconv.Itoa(source.set)])
		if err != nil {
			return primitive{}, false, err
		}
		uv, err := d.vec2()
		if err != nil || len(uv) != len(positions) {
			return primitive{}, false, refuse("corrupt", "", err)
		}
		if source.xf != nil {
			for i := range uv {
				uv[i] = source.xf.apply(uv[i])
			}
		}
		out.uvs = append(out.uvs, uv)
	}
	return out, true, nil
}

// convertDocument is the shared tail of GLB and glTF import: build the static
// model, write it, validate it.
func convertDocument(ctx context.Context, doc *gDoc, buffers [][]byte, policy modelinput.Policy, m *meter) (Result, error) {
	r := &reader{
		ctx: ctx, doc: doc, buffers: buffers, policy: policy, meter: m,
		elementCap:  max(policy.Limits.MaxVertices, 3*policy.Limits.MaxTriangles),
		model:       &outModel{},
		notices:     map[string]bool{},
		parsed:      map[int]*parsedMaterial{},
		plans:       map[string]materialPlan{},
		textures:    map[int]int{},
		textureKeys: map[[2]int]int{},
		samplers:    map[int]int{},
		images:      map[int]int{},
		meshCache:   map[int]int{},
	}
	model, err := r.build()
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	for _, code := range schemaNoticeOrder() {
		if r.notices[code] {
			result.Notices = append(result.Notices, code)
		}
	}
	return finishModel(ctx, model, policy, result)
}

// noticeOrder is the order notices are reported in: the one in schema.ImportNotices.
func schemaNoticeOrder() []string {
	return []string{NoticeIgnoredMotion, NoticeIgnoredFeatures, NoticeSimplifiedAppearance, NoticeExternalIgnored}
}
