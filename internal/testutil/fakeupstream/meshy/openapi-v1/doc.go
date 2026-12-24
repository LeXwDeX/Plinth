// Package meshyopenapiv1 is the fake of the Meshy OpenAPI v1 routes the Catalog
// uses (https://api.meshy.ai/openapi/v1): balance, text-to-image,
// image-to-image, image-to-3d, multi-image-to-3d, remesh, convert, retexture,
// rigging, animations, uv-unwrap, resize, print/analyze, print/multi-color and
// text-to-motion. It is mounted at /meshy/openapi/v1; a Plinth stack points
// meshy_base_url at <fake>/meshy because the adapter appends openapi/<version>.
// This version is frozen once released: a new Meshy route version gets its own
// sibling package and never edits this one.
//
// Answers the committed samples cannot hold are constructed from the official
// documentation (checked 2026-11-08) and named in the endpoint notes:
//
//   - ScenarioForbidden answers the documented 403 {message} envelope
//     (https://docs.meshy.ai/en/api/errors).
//
//   - ScenarioRigNonHumanoid answers the rigging page's 422 pose-estimation
//     refusal (https://docs.meshy.ai/en/api/rigging).
//
//   - ScenarioTaskCanceled ends a task CANCELED (documented status enum).
//
//   - X-Fake-Task-Error selects a documented task_error type (invalid_input,
//     timeout, service_unavailable, server_error).
//
//   - The rigging request is checked against the page read on 2026-11-12
//     (https://docs.meshy.ai/en/api/rigging-and-animation, #277): skeleton_template
//     is one of the nine documented templates, include_fingers a boolean that
//     cannot go with texture_image_url, height_meters not negative; a violation
//     answers 400 {message}. The page also requires a biped rig for the two
//     options and answers 422 for a model that can only be rigged with the default
//     skeleton or without fingers; the fake judges no rig type and models neither
//     422. None of this has been requested from the real API, except the one
//     refusal below.
//
//   - include_fingers for a source task made with quad topology answers HTTP 400
//     {message} like the real API did on 2026-11-12 (#294): "include_fingers is not
//     available for a quad-topology model. Set include_fingers to false". The
//     topology is the one the source task's own request, or the request chain
//     behind it (a refine's preview, a remesh's or retexture's input task), names;
//     a source whose requests name none, and a model_url upload, are accepted.
//
//   - The remesh options of an image-to-3d request (and of the v2 text-to-3d
//     preview) are checked against the pages read on 2026-11-12 (#276,
//     core.GenerationRequestError): target_polycount is 100-300000 for a
//     remeshed standard model, 100-15000 for meshy-t2 and 100-30000 for
//     meshy-t2.5, quad topology is refused for the Smart Topology models,
//     decimation_mode is 1-4; a violation answers 400 {message}. The pages say
//     nothing about how a quad counts toward target_polycount: one real task
//     (2026-11-12, #294) delivered a GLB of 22540 triangles, from an FBX of 11401
//     faces, for a quad target of 10000 (about 2.25 triangles per target face).
//     The fake delivers a fixed model whatever the target, and its own estimate of
//     the faces a task delivers (core.facesOf, read only by the 380000-triangle
//     rigging and 40000-face UV unwrap limits) still counts a quad as two
//     triangles. Whether the texture of a remeshed image-to-3d task is generated
//     on the remeshed mesh is not modelled. None of the range checks has been
//     requested from the real API.
//
//   - PENDING, CANCELED and non-rigging FAILED poll bodies follow the field
//     documentation of each task object; texture_urls and PBR maps follow the
//     request's should_texture/enable_pbr options. An image-to-3d or
//     multi-image-to-3d with should_texture=false delivers a GLB with one
//     material and no texture or image, like the real Meshy 7.1 Image to 3D
//     task of 2026-11-28 (#704, core/untextured.go); only that endpoint was
//     observed, and only from Plinth's side.
//
//   - The create requests of text-to-image, image-to-image, image-to-3d,
//     multi-image-to-3d, retexture, animations and text-to-motion are checked
//     against the pages read on 2026-11-24 (#542, core/validate.go): enums,
//     counts, character limits and the documented conflicts answer 400
//     {message}; image-to-image takes reference_image_urls or an input_task_id
//     of a succeeded image task. The refusal texts are constructed.
//
//   - consumed_credits follows the request from the Pricing page (core/
//     credits.go), from the first poll on; the prices real captures showed are
//     asserted and the cells the page leaves open are named in core.Credits. A
//     FAILED task reports 0; task-failed-charged keeps the price (#1357,
//     constructed: no failed task that was charged has been seen) and
//     task-timeout-unreported reports null (#1360, constructed).
//
//   - core/webhook.go is the sender of the account-level webhook of the
//     Webhooks page: whole task object, progress 50/100/0, the official headers,
//     retries, duplicates, reordering and deactivation, all constructed from the
//     page (no real delivery has been received).
//
// print/analyze and print/multi-color are served here for the tasks created
// before #946 moved the three printability Offerings to /openapi/v2/print/*
// (their frozen snapshots still read these routes). print/repair (POST
// /openapi/v1/print/repair and its poll/delete routes) is deliberately not
// served on v1: it was never enabled there and no real v1 sample exists. Its
// fake is the constructed v2 one in openapi-v2 (#946).
package meshyopenapiv1
