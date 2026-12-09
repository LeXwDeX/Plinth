// Plinth FBX static-mesh extractor: a WASI command wrapping ufbx.
//
// Stateless request/response over stdin/stdout. The host sends a fixed header
// followed by the raw FBX bytes; the module answers with one response buffer
// that is written only after every limit has been checked. Bones, skin weights,
// animation and blend shapes are never exported: a skinned mesh is baked once at
// the pose stored in the file (ufbx skinning evaluation, no animation sampling)
// and the response only reports that skin/animation/morph data was ignored.
// No file system, environment, clock or network access is used.
//
// All integers are little-endian. See README.md for the wire layout.
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "ufbx.h"

#define REQ_MAGIC 0x58424650u /* "PFBX" */
#define RES_MAGIC 0x52424650u /* "PFBR" */
#define PROTO_VERSION 1u

enum {
	ST_OK = 0,
	ST_BAD_REQUEST = 1,
	ST_INVALID_FBX = 2,
	ST_UNSUPPORTED = 3,
	ST_BUDGET = 4,
	ST_INTERNAL = 5,
};

enum {
	FL_HAS_SKIN = 1u << 0,
	FL_HAS_ANIMATION = 1u << 1,
	FL_HAS_BLEND_SHAPES = 1u << 2,
	FL_DROPPED_TEXTURE = 1u << 3,
	FL_NO_GEOMETRY = 1u << 4,
};

typedef struct {
	uint32_t magic, version, flags, reserved;
	uint64_t max_output_bytes;  // response size ceiling
	uint64_t max_ufbx_bytes;    // ufbx memory_limit for temp and for result allocators
	uint64_t max_triangles;     // triangles after triangulation, whole scene
	uint64_t max_input_bytes;   // declared FBX length ceiling
	uint64_t fbx_length;
} request_header;

typedef struct {
	uint32_t magic, version, status, flags;
	uint32_t material_count, primitive_count, texture_count, warning_count;
	uint32_t file_version, memory_pages;
	uint32_t bone_count, anim_stack_count;
	double original_unit_meters;
	uint32_t original_up_axis, reserved[3];
	char message[128];
} response_header;

typedef struct {
	uint8_t *data;
	size_t size, capacity, limit;
	int failed;
} buffer;

static int buf_reserve(buffer *b, size_t extra) {
	if (b->failed) return 0;
	if (extra > b->limit || b->size > b->limit - extra) { b->failed = 2; return 0; }
	size_t need = b->size + extra;
	if (need > b->capacity) {
		size_t cap = b->capacity ? b->capacity : 4096;
		while (cap < need) cap = cap > SIZE_MAX / 2 ? need : cap * 2;
		if (cap > b->limit) cap = b->limit;
		uint8_t *p = (uint8_t *)realloc(b->data, cap);
		if (!p) { b->failed = 1; return 0; }
		b->data = p;
		b->capacity = cap;
	}
	return 1;
}

static void buf_put(buffer *b, const void *src, size_t n) {
	if (!buf_reserve(b, n)) return;
	memcpy(b->data + b->size, src, n);
	b->size += n;
}

static void buf_u32(buffer *b, uint32_t v) { buf_put(b, &v, 4); }
static void buf_pad4(buffer *b) {
	static const uint8_t zero[4] = {0, 0, 0, 0};
	size_t pad = (4 - (b->size & 3)) & 3;
	if (pad) buf_put(b, zero, pad);
}

typedef struct {
	float p[3];
	float n[3];
	float uv[2];
} vertex;

typedef struct {
	float base_color[4];
	int32_t texture;
} material_out;

static float clamp01(float v) { return !isfinite(v) ? 1.0f : v < 0.0f ? 0.0f : v > 1.0f ? 1.0f : v; }
static float finite_or_zero(float v) { return isfinite(v) ? v : 0.0f; }

// Makes one triangle safe for a glTF consumer: positions must be finite, normals
// are normalised, and a missing/zero/non-finite normal falls back to the face normal.
static int finish_triangle(vertex *t) {
	for (int i = 0; i < 3; i++)
		for (int c = 0; c < 3; c++)
			if (!isfinite(t[i].p[c])) return 0;
	double e1[3], e2[3], g[3];
	for (int c = 0; c < 3; c++) { e1[c] = (double)t[1].p[c] - t[0].p[c]; e2[c] = (double)t[2].p[c] - t[0].p[c]; }
	g[0] = e1[1] * e2[2] - e1[2] * e2[1];
	g[1] = e1[2] * e2[0] - e1[0] * e2[2];
	g[2] = e1[0] * e2[1] - e1[1] * e2[0];
	double gl = sqrt(g[0] * g[0] + g[1] * g[1] + g[2] * g[2]);
	if (gl > 0 && isfinite(gl)) { g[0] /= gl; g[1] /= gl; g[2] /= gl; } else { g[0] = 0; g[1] = 1; g[2] = 0; }
	for (int i = 0; i < 3; i++) {
		double n[3] = {t[i].n[0], t[i].n[1], t[i].n[2]};
		double l = sqrt(n[0] * n[0] + n[1] * n[1] + n[2] * n[2]);
		if (!isfinite(l) || l < 1e-6) { n[0] = g[0]; n[1] = g[1]; n[2] = g[2]; l = 1; }
		for (int c = 0; c < 3; c++) t[i].n[c] = (float)(n[c] / l);
	}
	return 1;
}

static int is_png(const ufbx_blob *c) {
	static const uint8_t sig[8] = {0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a};
	return c->size >= 8 && memcmp(c->data, sig, 8) == 0;
}
static int is_jpeg(const ufbx_blob *c) {
	return c->size >= 3 && ((const uint8_t *)c->data)[0] == 0xff && ((const uint8_t *)c->data)[1] == 0xd8 && ((const uint8_t *)c->data)[2] == 0xff;
}

static void fail(response_header *h, uint32_t status, const char *msg) {
	h->status = status;
	memset(h->message, 0, sizeof h->message);
	strncpy(h->message, msg, sizeof h->message - 1);
}

static int write_all(const void *data, size_t n) {
	const uint8_t *p = (const uint8_t *)data;
	while (n) {
		size_t w = fwrite(p, 1, n, stdout);
		if (w == 0) return 0;
		p += w;
		n -= w;
	}
	return fflush(stdout) == 0;
}

static int send_failure(uint32_t status, const char *msg) {
	response_header h;
	memset(&h, 0, sizeof h);
	h.magic = RES_MAGIC;
	h.version = PROTO_VERSION;
	h.memory_pages = (uint32_t)__builtin_wasm_memory_size(0);
	fail(&h, status, msg);
	return write_all(&h, sizeof h) ? 0 : 1;
}

// Whether this node's copy of its mesh is exported. A node-local mesh is baked once
// per node. Skinned positions are already world space (ufbx evaluates them once per
// mesh, using its first instance as the unweighted-vertex fallback), so a skinned
// mesh shared by several nodes is exported once, from that first instance.
static int exported_instance(const ufbx_node *node) {
	const ufbx_mesh *m = node->mesh;
	if (!m) return 0;
	return m->skinned_is_local || m->instances.count == 0 || m->instances.data[0] == node;
}

static uint32_t classify(ufbx_error_type t) {
	switch (t) {
	case UFBX_ERROR_OUT_OF_MEMORY:
	case UFBX_ERROR_MEMORY_LIMIT:
	case UFBX_ERROR_ALLOCATION_LIMIT:
	case UFBX_ERROR_NODE_DEPTH_LIMIT:
		return ST_BUDGET;
	case UFBX_ERROR_UNSUPPORTED_VERSION:
		return ST_UNSUPPORTED;
	default:
		return ST_INVALID_FBX;
	}
}

int main(void) {
	request_header req;
	if (fread(&req, sizeof req, 1, stdin) != 1 || req.magic != REQ_MAGIC || req.version != PROTO_VERSION)
		return send_failure(ST_BAD_REQUEST, "bad request header");
	if (req.fbx_length == 0) return send_failure(ST_INVALID_FBX, "Empty file");
	if (req.fbx_length > req.max_input_bytes || req.fbx_length > (uint64_t)SIZE_MAX / 2)
		return send_failure(ST_BUDGET, "input exceeds budget");
	uint8_t *input = (uint8_t *)malloc((size_t)req.fbx_length);
	if (!input) return send_failure(ST_BUDGET, "out of memory reading input");
	if (fread(input, 1, (size_t)req.fbx_length, stdin) != (size_t)req.fbx_length)
		return send_failure(ST_BAD_REQUEST, "truncated request body");

	ufbx_load_opts opts;
	memset(&opts, 0, sizeof opts);
	opts.temp_allocator.memory_limit = (size_t)req.max_ufbx_bytes;
	opts.result_allocator.memory_limit = (size_t)req.max_ufbx_bytes;
	opts.file_format = UFBX_FILE_FORMAT_FBX; // never sniff OBJ/MTL
	opts.no_format_from_extension = true;
	opts.load_external_files = false;
	opts.ignore_missing_external_files = true;
	opts.ignore_animation = true; // keyframes are never read; stacks are still counted
	opts.evaluate_skinning = true;
	opts.generate_missing_normals = true;
	opts.node_depth_limit = 256;
	opts.target_axes = ufbx_axes_right_handed_y_up;
	opts.target_unit_meters = 1.0;
	opts.handedness_conversion_axis = UFBX_MIRROR_AXIS_Z;

	ufbx_error err;
	memset(&err, 0, sizeof err);
	ufbx_scene *scene = ufbx_load_memory(input, (size_t)req.fbx_length, &opts, &err);
	free(input);
	input = NULL;
	if (!scene) {
		char msg[128];
		size_t n = err.description.length < sizeof msg - 1 ? err.description.length : sizeof msg - 1;
		memcpy(msg, err.description.data, n);
		msg[n] = 0;
		return send_failure(classify(err.type), msg);
	}

	if (scene->metadata.has_warning[UFBX_WARNING_UNSUPPORTED_VERSION]) {
		ufbx_free_scene(scene);
		return send_failure(ST_UNSUPPORTED, "Unsupported FBX version");
	}

	response_header h;
	memset(&h, 0, sizeof h);
	h.magic = RES_MAGIC;
	h.version = PROTO_VERSION;
	h.file_version = scene->metadata.version;
	h.warning_count = (uint32_t)scene->metadata.warnings.count;
	h.bone_count = (uint32_t)scene->bones.count;
	h.anim_stack_count = (uint32_t)scene->anim_stacks.count;
	h.original_unit_meters = scene->settings.original_unit_meters;
	h.original_up_axis = (uint32_t)scene->settings.original_axis_up;
	if (scene->skin_deformers.count) h.flags |= FL_HAS_SKIN;
	if (scene->anim_stacks.count) h.flags |= FL_HAS_ANIMATION;
	if (scene->blend_deformers.count) h.flags |= FL_HAS_BLEND_SHAPES;

	// Budget: total triangles over every exported mesh instance, before any allocation.
	uint64_t triangles = 0;
	for (size_t i = 0; i < scene->nodes.count; i++) {
		const ufbx_node *node = scene->nodes.data[i];
		if (exported_instance(node)) triangles += node->mesh->num_triangles;
	}
	if (triangles > req.max_triangles) {
		ufbx_free_scene(scene);
		return send_failure(ST_BUDGET, "triangle count exceeds budget");
	}

	buffer out = {0};
	out.limit = (size_t)req.max_output_bytes;
	uint32_t material_count = (uint32_t)scene->materials.count + 1; // last slot: default material
	material_out *materials = (material_out *)calloc(material_count, sizeof *materials);
	// Texture cache: one slot per file, then one per texture for embedded images that have no file name.
	size_t texture_slots = scene->texture_files.count + scene->textures.count;
	int32_t *texture_of_file = (int32_t *)malloc((texture_slots + 1) * sizeof(int32_t));
	if (!materials || !texture_of_file) {
		free(materials);
		free(texture_of_file);
		ufbx_free_scene(scene);
		return send_failure(ST_BUDGET, "out of memory");
	}
	for (size_t i = 0; i < texture_slots + 1; i++) texture_of_file[i] = -1;
	for (uint32_t i = 0; i < material_count; i++) {
		materials[i].base_color[0] = materials[i].base_color[1] = materials[i].base_color[2] = materials[i].base_color[3] = 1.0f;
		materials[i].texture = -1;
	}

	// Pass 1: primitives into a scratch buffer; textures are numbered as they are used.
	buffer prim = {0};
	prim.limit = out.limit;
	buffer tex = {0};
	tex.limit = out.limit;
	uint32_t primitive_count = 0, texture_count = 0;
	uint32_t *tri_idx = NULL;
	size_t tri_idx_cap = 0;
	int internal_error = 0; // converter invariant broken: reported as ST_INTERNAL, not as a budget problem

	for (size_t ni = 0; ni < scene->nodes.count && !prim.failed && !internal_error; ni++) {
		const ufbx_node *node = scene->nodes.data[ni];
		const ufbx_mesh *mesh = node->mesh;
		if (!exported_instance(node) || mesh->num_triangles == 0) continue;
		ufbx_matrix nmat = ufbx_matrix_for_normals(&node->geometry_to_world);
		// A mirroring node transform (negative determinant) turns the baked triangles
		// inside out; swap two corners so the winding matches the normals again.
		int mirrored = mesh->skinned_is_local && ufbx_matrix_determinant(&node->geometry_to_world) < 0;
		size_t need = mesh->max_face_triangles * 3;
		if (need > tri_idx_cap) {
			uint32_t *p = (uint32_t *)realloc(tri_idx, need * sizeof(uint32_t));
			if (!p) { prim.failed = 1; break; }
			tri_idx = p;
			tri_idx_cap = need;
		}
		// Skinned positions are already in world space, but a per-vertex skin matrix
		// can mirror too (e.g. a skin bound to a negatively scaled mesh node). ufbx
		// then derives the skinned normals from the mirrored winding, so they point
		// inward: such triangles get their winding swapped and their normals negated.
		uint8_t *skin_mirror = NULL;
		if (!mesh->skinned_is_local && mesh->skin_deformers.count > 0) {
			const ufbx_skin_deformer *skin = mesh->skin_deformers.data[0]; // the deformer ufbx evaluated
			const ufbx_matrix *fallback = mesh->instances.count > 0 ? &mesh->instances.data[0]->geometry_to_world : NULL;
			skin_mirror = (uint8_t *)calloc(mesh->num_vertices ? mesh->num_vertices : 1, 1);
			if (!skin_mirror) { prim.failed = 1; break; }
			int any = 0;
			for (size_t vi = 0; vi < mesh->num_vertices && vi < skin->vertices.count; vi++) {
				ufbx_matrix sm = ufbx_get_skin_vertex_matrix(skin, vi, fallback);
				skin_mirror[vi] = ufbx_matrix_determinant(&sm) < 0;
				any |= skin_mirror[vi];
			}
			if (!any) { free(skin_mirror); skin_mirror = NULL; }
		}
		for (size_t pi = 0; pi < mesh->material_parts.count && !prim.failed && !internal_error; pi++) {
			const ufbx_mesh_part *part = &mesh->material_parts.data[pi];
			if (part->num_triangles == 0) continue;
			// wasm32 size_t: keep corners * sizeof(vertex) from wrapping into a small allocation.
			if (part->num_triangles > SIZE_MAX / (3 * sizeof(vertex))) { prim.failed = 2; break; }
			size_t corners = part->num_triangles * 3;
			vertex *vs = (vertex *)malloc(corners * sizeof(vertex));
			uint32_t *idx = (uint32_t *)malloc(corners * sizeof(uint32_t));
			if (!vs || !idx) { free(vs); free(idx); prim.failed = 1; break; }
			size_t k = 0;
			int bad_geometry = 0;
			for (size_t fi = 0; fi < part->face_indices.count; fi++) {
				ufbx_face face = mesh->faces.data[part->face_indices.data[fi]];
				uint32_t nt = ufbx_triangulate_face(tri_idx, tri_idx_cap, mesh, face);
				if ((size_t)nt * 3 > corners - k) { internal_error = 1; break; } // more triangles than ufbx counted
				for (uint32_t t = 0; t < nt * 3; t++) {
					uint32_t ci = tri_idx[t];
					vertex *v = &vs[k++];
					memset(v, 0, sizeof *v);
					ufbx_vec3 pos = ufbx_get_vertex_vec3(&mesh->skinned_position, ci);
					ufbx_vec3 nor = ufbx_get_vertex_vec3(&mesh->skinned_normal, ci);
					if (mesh->skinned_is_local) {
						pos = ufbx_transform_position(&node->geometry_to_world, pos);
						nor = ufbx_transform_direction(&nmat, nor);
					}
					v->p[0] = (float)pos.x; v->p[1] = (float)pos.y; v->p[2] = (float)pos.z;
					v->n[0] = (float)nor.x; v->n[1] = (float)nor.y; v->n[2] = (float)nor.z;
					if (mesh->vertex_uv.exists) {
						ufbx_vec2 uv = ufbx_get_vertex_vec2(&mesh->vertex_uv, ci);
						v->uv[0] = finite_or_zero((float)uv.x);
						v->uv[1] = 1.0f - finite_or_zero((float)uv.y); // glTF origin is top-left
					}
					if (k % 3 == 0) {
						int flip = mirrored;
						if (skin_mirror) {
							int neg = 0;
							for (uint32_t c = t - 2; c <= t; c++) neg += skin_mirror[mesh->vertex_indices.data[tri_idx[c]]];
							if (neg >= 2) {
								flip = 1;
								for (size_t c = k - 3; c < k; c++)
									for (int a = 0; a < 3; a++) vs[c].n[a] = -vs[c].n[a];
							}
						}
						if (flip) { vertex tmp = vs[k - 2]; vs[k - 2] = vs[k - 1]; vs[k - 1] = tmp; }
						if (!finish_triangle(&vs[k - 3])) bad_geometry = 1;
					}
				}
			}
			if (bad_geometry) { free(vs); free(idx); free(skin_mirror); free(tri_idx); ufbx_free_scene(scene); free(materials); free(texture_of_file); free(prim.data); free(tex.data); return send_failure(ST_INVALID_FBX, "Non-finite vertex position"); }
			if (internal_error || k != corners) { free(vs); free(idx); internal_error = 1; break; }
			ufbx_vertex_stream stream = { vs, corners, sizeof(vertex) };
			ufbx_error gerr;
			memset(&gerr, 0, sizeof gerr);
			size_t unique = ufbx_generate_indices(&stream, 1, idx, corners, NULL, &gerr);
			if (gerr.type != UFBX_ERROR_NONE) {
				// Running out of guest memory is a budget problem; anything else is a broken invariant.
				free(vs); free(idx);
				if (classify(gerr.type) == ST_BUDGET) prim.failed = 1; else internal_error = 1;
				break;
			}

			// Material for this part: node override first, then mesh slot.
			uint32_t mat_index = (uint32_t)scene->materials.count; // default
			const ufbx_material *mat = NULL;
			if (node->materials.count > part->index) mat = node->materials.data[part->index];
			else if (mesh->materials.count > part->index) mat = mesh->materials.data[part->index];
			if (mat) {
				mat_index = (uint32_t)mat->element.typed_id;
				const ufbx_material_map *bc = &mat->pbr.base_color;
				// FBX DiffuseFactor scales DiffuseColor (and the texture); glTF has one baseColorFactor.
				double factor = mat->pbr.base_factor.has_value ? mat->pbr.base_factor.value_real : 1.0;
				if (!isfinite(factor)) factor = 1.0;
				if (bc->has_value) {
					materials[mat_index].base_color[0] = clamp01((float)(bc->value_vec4.x * factor));
					materials[mat_index].base_color[1] = clamp01((float)(bc->value_vec4.y * factor));
					materials[mat_index].base_color[2] = clamp01((float)(bc->value_vec4.z * factor));
				} else {
					for (int c = 0; c < 3; c++) materials[mat_index].base_color[c] = clamp01((float)factor);
				}
				const ufbx_texture *t = bc->texture_enabled ? bc->texture : NULL;
				if (t && t->type == UFBX_TEXTURE_FILE && materials[mat_index].texture < 0) {
					const ufbx_blob *c = &t->content;
					if (c->size && (is_png(c) || is_jpeg(c))) {
						size_t fi2 = t->file_index == UFBX_NO_INDEX ? scene->texture_files.count + t->element.typed_id : t->file_index;
						if (texture_of_file[fi2] < 0) {
							buf_u32(&tex, is_png(c) ? 0u : 1u);
							buf_u32(&tex, (uint32_t)c->size);
							buf_put(&tex, c->data, c->size);
							buf_pad4(&tex);
							texture_of_file[fi2] = (int32_t)texture_count++;
						}
						materials[mat_index].texture = texture_of_file[fi2];
					} else {
						h.flags |= FL_DROPPED_TEXTURE; // external reference or unsupported format
					}
				} else if (t && t->type == UFBX_TEXTURE_FILE) {
					// already resolved for this material
				} else if (t) {
					h.flags |= FL_DROPPED_TEXTURE;
				}
			}
			buf_u32(&prim, mat_index);
			buf_u32(&prim, (uint32_t)unique);
			buf_u32(&prim, (uint32_t)corners);
			buf_u32(&prim, mesh->vertex_uv.exists ? 1u : 0u);
			// SoA: positions, normals, uvs, indices
			for (size_t i = 0; i < unique; i++) buf_put(&prim, vs[i].p, 12);
			for (size_t i = 0; i < unique; i++) buf_put(&prim, vs[i].n, 12);
			if (mesh->vertex_uv.exists)
				for (size_t i = 0; i < unique; i++) buf_put(&prim, vs[i].uv, 8);
			buf_put(&prim, idx, corners * sizeof(uint32_t));
			primitive_count++;
			free(vs);
			free(idx);
		}
		free(skin_mirror);
	}
	free(tri_idx);
	ufbx_free_scene(scene);
	scene = NULL;

	if (internal_error || prim.failed || tex.failed) {
		int over_limit = prim.failed == 2 || tex.failed == 2;
		free(prim.data); free(tex.data); free(materials); free(texture_of_file);
		if (internal_error) return send_failure(ST_INTERNAL, "internal conversion error");
		return send_failure(ST_BUDGET, over_limit ? "output exceeds budget" : "out of memory");
	}
	if (primitive_count == 0) h.flags |= FL_NO_GEOMETRY;
	h.material_count = material_count;
	h.primitive_count = primitive_count;
	h.texture_count = texture_count;
	h.memory_pages = (uint32_t)__builtin_wasm_memory_size(0);

	buf_put(&out, &h, sizeof h);
	for (uint32_t i = 0; i < material_count; i++) {
		buf_put(&out, materials[i].base_color, 16);
		buf_u32(&out, (uint32_t)materials[i].texture);
	}
	buf_put(&out, prim.data, prim.size);
	free(prim.data);
	buf_put(&out, tex.data, tex.size);
	free(tex.data);
	free(materials);
	free(texture_of_file);
	if (out.failed) {
		free(out.data);
		return send_failure(ST_BUDGET, "output exceeds budget");
	}
	int ok = write_all(out.data, out.size);
	free(out.data);
	return ok ? 0 : 1;
}
