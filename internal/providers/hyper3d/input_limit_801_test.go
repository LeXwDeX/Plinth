package hyper3d

import (
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #801: an input-limit refusal from imagewire.EncodeMultipart is already a
// classified ProviderError with its UserFacing Schema text; the multipart
// submission keeps it as it is, while any other local encoding error is still
// read as the generic invalid input.
func TestMultipartInputFailureKeepsAClassifiedRefusal(t *testing.T) {
	offering := generation.Offering{ExecutionMessages: generation.ExecutionMessages{InputImageTooLarge: "「{label}」为 {size}，超过 {limit}"}}
	refusal := generation.ProviderInputRefusal(offering, schema.InputRefusalImageTooLarge,
		schema.InputRefusalValues{Label: "参考图", Size: "30 MB", Limit: "20 MB"}, generation.FailureInvalidInput, false, "")
	if got := multipartInputFailure("上游文件输入无效", refusal); got != refusal {
		t.Fatalf("multipartInputFailure = %v, want the classified refusal unchanged", got)
	}
	if got := generation.UserFacingDetail(multipartInputFailure("上游文件输入无效", refusal)); got != "「参考图」为 30 MB，超过 20 MB" {
		t.Fatalf("UserFacingDetail = %q", got)
	}

	plain := multipartInputFailure("上游文件输入无效", errors.New("参数 image 图片无法解码"))
	var provider *generation.ProviderError
	if !errors.As(plain, &provider) || provider.Failure == nil || provider.Failure.Class != generation.FailureInvalidInput ||
		provider.Failure.Retryable || provider.Failure.SafeDetail != "上游文件输入无效" {
		t.Fatalf("multipartInputFailure(plain) = %#v, want the generic invalid input", plain)
	}
}
