package importer

import (
	"errors"
	"net/http"
	"testing"

	"github.com/openai/openai-go/v3"
)

func TestIsContentFilterError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "azure content_filter code",
			err: &openai.Error{
				StatusCode: http.StatusBadRequest,
				Code:       "content_filter",
				Message:    "The response was filtered due to the prompt triggering Azure OpenAI's content management policy.",
			},
			want: true,
		},
		{
			name: "jailbreak message",
			err: &openai.Error{
				StatusCode: http.StatusBadRequest,
				Message:    "Prompt blocked by jailbreak detection",
			},
			want: true,
		},
		{
			name: "unrelated bad request",
			err: &openai.Error{
				StatusCode: http.StatusBadRequest,
				Code:       "invalid_request_error",
				Message:    "Invalid JSON schema",
			},
			want: false,
		},
		{
			name: "server error",
			err: &openai.Error{
				StatusCode: http.StatusInternalServerError,
				Code:       "content_filter",
			},
			want: false,
		},
		{
			name: "non-openai error",
			err:  errors.New("network timeout"),
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isContentFilterError(tc.err); got != tc.want {
				t.Fatalf("isContentFilterError() = %v, want %v", got, tc.want)
			}
		})
	}
}
