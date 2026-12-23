package metadata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/jarcoal/httpmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type TokenMockclient struct {
	Token            string
	GenerateTokenErr error
}

func (m *TokenMockclient) GenerateToken(ctx context.Context, opts ...TokenOption) (string, error) {
	if m.GenerateTokenErr != nil {
		return "", m.GenerateTokenErr
	}
	return m.Token, nil
}

func TestGenerateToken_Success(t *testing.T) {
	mockClient := &TokenMockclient{
		Token: "mock-token-value",
	}

	token, err := mockClient.GenerateToken(context.Background())

	assert.NoError(t, err, "Expected no error")
	assert.Equal(t, "mock-token-value", token, "Unexpected token")
}

func TestGenerateToken_Error(t *testing.T) {
	mockClient := &TokenMockclient{
		GenerateTokenErr: errors.New("mock error"),
	}

	token, err := mockClient.GenerateToken(context.Background())

	assert.Error(t, err, "Expected an error")
	assert.Equal(t, "", token, "Expected empty token")
	assert.EqualError(t, err, "mock error", "Unexpected error message")
}

type bufferedLogger struct{ bytes.Buffer }

func (l *bufferedLogger) Errorf(format string, args ...any) { fmt.Fprintf(l, format, args...) }
func (l *bufferedLogger) Warnf(format string, args ...any)  { fmt.Fprintf(l, format, args...) }
func (l *bufferedLogger) Debugf(format string, args ...any) { fmt.Fprintf(l, format, args...) }

func TestMetadataTokenRedactedFromDebugLogs(t *testing.T) {
	for _, tc := range []struct {
		name        string
		envDebug    string
		clientDebug bool
	}{
		{name: "debug option", envDebug: "false", clientDebug: true},
		{name: "environment", envDebug: "true"},
		{name: "environment and debug option", envDebug: "true", clientDebug: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LINODE_DEBUG", tc.envDebug)
			stderr, err := os.CreateTemp(t.TempDir(), "stderr")
			require.NoError(t, err)
			originalStderr := os.Stderr
			os.Stderr = stderr
			t.Cleanup(func() {
				os.Stderr = originalStderr
				assert.NoError(t, stderr.Close())
			})

			const initialToken = "initial-metadata-token-secret"
			const generatedToken = "generated-metadata-token-secret"
			const refreshedToken = "refreshed-metadata-token-secret"
			const responseHeaderToken = "response-header-token-secret"
			const label = "debug-response-label"
			httpClient := &http.Client{}
			transport := httpmock.NewMockTransport()
			httpClient.Transport = transport
			transport.RegisterResponder(http.MethodPut, mockMetadataHost+"/token", httpmock.ResponderFromMultipleResponses([]*http.Response{
				httpmock.NewJsonResponseOrPanic(http.StatusOK, []string{initialToken}),
				httpmock.NewJsonResponseOrPanic(http.StatusOK, []string{generatedToken}),
				httpmock.NewJsonResponseOrPanic(http.StatusOK, []string{refreshedToken}),
			}))
			var sentToken string
			transport.RegisterResponder(http.MethodGet, mockMetadataHost+"/instance", func(req *http.Request) (*http.Response, error) {
				sentToken = req.Header.Get(metadataTokenHeader)
				resp := httpmock.NewJsonResponseOrPanic(http.StatusOK, map[string]string{"label": label})
				resp.Header.Set(metadataTokenHeader, responseHeaderToken)
				return resp, nil
			})

			ctx := context.Background()
			var logger bufferedLogger
			opts := []ClientOption{ClientWithHTTPClient(httpClient), ClientWithLogger(&logger)}
			if tc.clientDebug {
				opts = append(opts, ClientWithDebug())
			}
			client, err := NewClient(ctx, opts...)
			require.NoError(t, err)
			assert.Empty(t, logger.String(), "the custom logger is installed after initialization")

			token, err := client.GenerateToken(ctx)
			require.NoError(t, err)
			assert.Equal(t, generatedToken, token)
			assert.NotContains(t, logger.String(), generatedToken)
			logger.Reset()

			instance, err := client.GetInstance(ctx)
			require.NoError(t, err)
			assert.Equal(t, label, instance.Label)
			assert.Equal(t, refreshedToken, sentToken)

			output := logger.String()
			if tc.clientDebug {
				assert.Contains(t, output, "/v1/token")
				assert.Contains(t, output, "/v1/instance")
				assert.Contains(t, output, "User-Agent: go-metadata")
				assert.Contains(t, output, "Metadata-Token: [REDACTED]")
				assert.Contains(t, output, label)
			} else {
				assert.Empty(t, output)
			}
			for _, secret := range []string{initialToken, refreshedToken, responseHeaderToken} {
				assert.NotContains(t, output, secret)
			}

			stderrOutput, err := os.ReadFile(stderr.Name())
			require.NoError(t, err)
			if tc.envDebug == "true" {
				assert.Contains(t, string(stderrOutput), "/v1/token")
				assert.Contains(t, string(stderrOutput), "[REDACTED]")
				assert.Equal(t, 1, bytes.Count(stderrOutput, []byte("/v1/token")))
				assert.NotContains(t, string(stderrOutput), initialToken)
			} else {
				assert.Empty(t, stderrOutput)
			}
		})
	}
}
