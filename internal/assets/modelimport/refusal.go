package modelimport

import (
	"errors"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// Refusal is why a file cannot be imported. Reason is one of schema.ImportReasons
// and is all a client or the public Task projection sees: the wording is a
// Product Schema message (failure.reason.import_<reason>), written in the
// reader's language. Arg fills that message's one {detail} placeholder (a
// format name or an extension name). Cause is diagnostic and never leaves the
// server.
type Refusal struct {
	Reason string
	Arg    string
	Cause  error
}

func (r *Refusal) Error() string {
	if r.Cause != nil {
		return r.Diagnostic() + ": " + r.Cause.Error()
	}
	return r.Diagnostic()
}

// Diagnostic is the language-neutral name of the refusal for logs and Provider
// SafeDetail. It is not wording: the sentence a person reads is the Schema
// message ReasonKey names.
func (r *Refusal) Diagnostic() string { return "model_import." + r.Reason }
func (r *Refusal) Unwrap() error      { return r.Cause }

func refuse(reason, arg string, cause error) *Refusal {
	return &Refusal{Reason: reason, Arg: arg, Cause: cause}
}

// ReasonKey is the Schema message key of the refusal. A reason that is not one
// of the Schema's codes is worded as "corrupt", so a requester never reads the
// diagnostic name a key without text would leave in Detail.
func (r *Refusal) ReasonKey() string {
	if slices.Contains(schema.ImportReasons(), r.Reason) {
		return schema.ImportReasonKey(r.Reason)
	}
	return schema.ImportReasonKey("corrupt")
}

// Class sorts a refusal the way the HTTP and Generation layers do.
type Class int

const (
	// ClassInput: the person's file is the problem; another file fixes it.
	ClassInput Class = iota
	// ClassLimit: the file is over a declared budget.
	ClassLimit
	// ClassUnsupported: the file uses something this import does not take.
	ClassUnsupported
	// ClassUnavailable: the local service could not run; trying again may work.
	ClassUnavailable
)

func (r *Refusal) Class() Class {
	switch r.Reason {
	case "limit_size", "limit_geometry", "limit_nodes", "limit_work", "limit_texture", "limit_text":
		return ClassLimit
	case "unsupported_format", "draco", "meshopt", "required_extension", "unsupported_transform", "version", "fbx_version":
		return ClassUnsupported
	case "unavailable":
		return ClassUnavailable
	}
	return ClassInput
}

// RefusalOf returns the Refusal inside err, translating a modelinput failure
// into the import's own reasons so every refusal a caller sees has one shape.
func RefusalOf(err error) *Refusal {
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return refusal
	}
	var input *modelinput.Error
	if !errors.As(err, &input) {
		return refuse("unavailable", "", err)
	}
	switch input.Kind {
	case modelinput.Limit:
		switch input.Reason {
		case "vertex_limit", "triangle_limit":
			return refuse("limit_geometry", "", err)
		case "node_limit":
			return refuse("limit_nodes", "", err)
		case "image_pixel_limit", "total_image_pixel_limit":
			return refuse("limit_texture", "", err)
		case "byte_limit", "json_byte_limit":
			return refuse("limit_size", "", err)
		}
		return refuse("limit_work", "", err)
	case modelinput.Unsupported:
		switch input.Reason {
		case "gltf_version":
			return refuse("version", "glTF", err)
		}
		return refuse("output_invalid", "", err)
	case modelinput.InvalidPolicy, modelinput.IO, modelinput.Canceled:
		return refuse("unavailable", "", err)
	}
	switch input.Reason {
	case "image_structure", "image_pixels":
		return refuse("corrupt_texture", "", err)
	case "empty_scene", "empty_geometry", "empty_primitive":
		return refuse("no_geometry", "", err)
	}
	return refuse("corrupt", "", err)
}

// Code is the Generation error code of the refusal, the one the HTTP layer maps
// to a status and Generation records on a failed step.
func (r *Refusal) Code() schema.ErrorCode {
	switch r.Class() {
	case ClassLimit:
		return schema.ErrModelInputLimit
	case ClassUnsupported:
		return schema.ErrUnsupportedModelInput
	case ClassUnavailable:
		return schema.ErrUnavailable
	}
	return schema.ErrInvalidModelInput
}

// DomainError is the refusal as a requester-facing domain error. It carries the
// Schema message key and its one argument, never prose: the HTTP layer, the
// Agent tools and MCP resolve the message in the reader's language from the
// Product Schema, the same text the failed import Task shows (Failure.Reason),
// so a Schema edit reaches the upload-time refusal too. Detail is only the
// diagnostic name, for logs and for a caller that cannot resolve a message.
func (r *Refusal) DomainError(operation string) *schema.Error {
	return &schema.Error{
		Code: r.Code(), Operation: operation, UserFacing: true,
		Detail: r.Diagnostic(), DetailKey: r.ReasonKey(), DetailValues: []string{"{detail}", r.Arg},
		Cause: r,
	}
}
