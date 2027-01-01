package catalog

import (
	"fmt"
	"math"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// validateOfferingModelLimits checks the two declarations a Processing Plan
// compares before anything is paid (#121): the triangle and file-size ceilings
// (#1495) a step puts on its source model, and how a step's request turns into triangles. The second
// is declared by processing Offerings (Meshy Remesh) and, since #304, by 3D
// generation Offerings whose face count a purpose's triangle budget bounds
// (Rodin Gen-2.5), with a factor that may be fractional.
func validateOfferingModelLimits(offering schemacontract.Offering) error {
	if limit := offering.SourceModelLimit; limit != nil {
		if limit.MaxTriangles < 0 || limit.MaxBytes < 0 || limit.MaxTriangles == 0 && limit.MaxBytes == 0 {
			return fmt.Errorf("Offering %q 的 source_model_limit 需要正的 max_triangles 或 max_bytes", offering.ID)
		}
		if limit.MaxTriangles > 0 && limit.CountBasis != schemacontract.SourceModelCountBasisTriangles ||
			limit.MaxTriangles == 0 && limit.CountBasis != "" {
			return fmt.Errorf("Offering %q 的 source_model_limit 的 max_triangles 与 count_basis=triangles 必须一起声明", offering.ID)
		}
		if alternative := limit.TriangleAlternative; alternative != "" &&
			(limit.MaxTriangles == 0 || strings.TrimSpace(alternative) != alternative || strings.ContainsAny(alternative, "{}") ||
				len([]rune(alternative)) > maxTaskSourceAlternativeRunes ||
				offering.ExecutionMessages.InputSourceFaceLimitAlternative == "") {
			return fmt.Errorf("Offering %q 的 source_model_limit.triangle_alternative 需要 max_triangles 与 generation_messages.input_source_face_limit_alternative，不含首尾空白与花括号，且不超过 %d 个字符",
				offering.ID, maxTaskSourceAlternativeRunes)
		}
		if limit.QuadParameter != "" && (limit.MaxTriangles == 0 || strings.TrimSpace(limit.QuadParameter) != limit.QuadParameter) {
			return fmt.Errorf("Offering %q 的 source_model_limit.quad_parameter 需要 max_triangles，且不含首尾空白", offering.ID)
		}
		hasSource := false
		for _, parameter := range offering.Parameters {
			if role, ok := schemacontract.SourceParameterRole(parameter); ok &&
				(role == schemacontract.SemanticSourceTask || role == schemacontract.SemanticSourceAsset) {
				hasSource = true
			}
		}
		if !hasSource {
			return fmt.Errorf("Offering %q 的 source_model_limit 需要 source-task 或 source-asset 参数", offering.ID)
		}
	}
	if estimate := offering.OutputTriangles; estimate != nil {
		if offering.Domain != schemacontract.DomainProcessing && offering.Domain != schemacontract.DomainModel3D {
			return fmt.Errorf("Offering %q 的 output_triangles 只用于 3D 生成与处理能力", offering.ID)
		}
		count, countOK := offeringParameter(offering.Parameters, estimate.CountParameter)
		topology, topologyOK := offeringParameter(offering.Parameters, estimate.TopologyParameter)
		if !countOK || count.Type != "number" || !topologyOK || topology.Type != "select" {
			return fmt.Errorf("Offering %q 的 output_triangles 需要 number 类型的 count_parameter 与 select 类型的 topology_parameter", offering.ID)
		}
		if len(estimate.TrianglesPerFace) != len(topology.Options) {
			return fmt.Errorf("Offering %q 的 output_triangles.triangles_per_face 必须覆盖拓扑参数的每个选项且不含多余项", offering.ID)
		}
		for _, option := range topology.Options {
			// A factor is positive and finite; it may be a decimal (a measured ratio).
			if factor, declared := estimate.TrianglesPerFace[option.Value]; !declared || !(factor > 0) || math.IsInf(factor, 0) {
				return fmt.Errorf("Offering %q 的 output_triangles.triangles_per_face[%q] 必须是正的有限数（可以是小数）", offering.ID, option.Value)
			}
		}
	}
	if limit := offering.SourceModelLimit; limit != nil && limit.MaxTriangles > 0 || offering.OutputTriangles != nil {
		messages := offering.ExecutionMessages.PlanSourceFaceLimit
		for _, placeholder := range []string{"{source_service}", "{service}", "{estimate}", "{limit}", "{choices}"} {
			if !strings.Contains(messages, placeholder) {
				return fmt.Errorf("Offering %q 声明了来源面数上限或输出面数换算，generation_messages.plan_source_face_limit 必须声明并包含 %s", offering.ID, placeholder)
			}
		}
	}
	return nil
}
