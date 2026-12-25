package common

import "testing"

func TestZeroUploadCeilingsKeepJSONProtection(t *testing.T) {
	t.Setenv(EnvMaxDocumentUploadSize, "0")
	t.Setenv(EnvMaxMultipartContentLength, "0")
	t.Setenv(EnvMaxJSONContentLength, "0")
	if GetMaxDocumentUploadBytes() != unlimitedUploadBytes || GetMaxMultipartRequestBodyBytes() != unlimitedUploadBytes {
		t.Fatal("explicit zero did not disable upload ceilings")
	}
	if GetMaxJSONRequestBodyBytes() != DefaultMaxJSONRequestBodyBytes {
		t.Fatal("upload policy disabled unrelated JSON protection")
	}
	t.Setenv(EnvMaxMultipartContentLength, "")
	t.Setenv(EnvMaxContentLength, "0")
	if GetMaxMultipartRequestBodyBytes() != unlimitedUploadBytes {
		t.Fatal("deployment upload policy was not honored")
	}
	t.Setenv(EnvMaxDocumentUploadSize, "4096")
	if GetMaxDocumentUploadBytes() != 4096 {
		t.Fatal("explicit positive upload ceiling was ignored")
	}
}
