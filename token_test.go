package metadata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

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
	for _, envDebug := range []bool{false, true} {
		t.Run(fmt.Sprintf("env_debug_%t", envDebug), func(t *testing.T) {
			t.Setenv("LINODE_DEBUG", fmt.Sprint(envDebug))
			ctx := context.Background()
			const baseURL = "http://metadata.test"
			const initialToken = "initial-metadata-token-secret"
			const refreshedToken = "refreshed-metadata-token-secret"
			const rawToken = "raw-metadata-token-secret"
			httpClient := &http.Client{}
			httpmock.ActivateNonDefault(httpClient)
			t.Cleanup(httpmock.DeactivateAndReset)
			tokens := []string{initialToken, refreshedToken, rawToken}
			httpmock.RegisterResponder(http.MethodPut, baseURL+"/v1/token", func(req *http.Request) (*http.Response, error) {
				require.NotEmpty(t, tokens)
				token := tokens[0]
				tokens = tokens[1:]
				return httpmock.NewJsonResponse(200, []string{token})
			})
			var sentToken string
			httpmock.RegisterResponder(http.MethodGet, baseURL+"/v1/instance", func(req *http.Request) (*http.Response, error) {
				sentToken = req.Header.Get(metadataTokenHeader)
				return httpmock.NewJsonResponse(200, map[string]string{"label": "debug-response-label"})
			})

			var logger bufferedLogger
			opts := []ClientOption{ClientWithBaseURL(baseURL), ClientWithHTTPClient(httpClient), ClientWithLogger(&logger)}
			if !envDebug {
				opts = append(opts, ClientWithDebug())
			}
			client, err := NewClient(ctx, opts...)
			require.NoError(t, err)
			client.managedTokenExpiry = time.Now().Add(time.Hour)

			_, err = client.R(ctx).EnableGenerateCurlOnDebug().Get("instance")
			require.NoError(t, err)
			assert.Equal(t, initialToken, sentToken)

			client.managedTokenExpiry = time.Time{}
			_, err = client.GetInstance(ctx)
			require.NoError(t, err)
			assert.Equal(t, refreshedToken, sentToken)

			resp, err := client.R(ctx).Put(baseURL + "/v1/token")
			require.NoError(t, err)
			assert.JSONEq(t, `["`+rawToken+`"]`, resp.String())

			output := logger.String()
			assert.NotContains(t, output, initialToken)
			assert.NotContains(t, output, refreshedToken)
			assert.NotContains(t, output, rawToken)
			assert.Contains(t, output, "/v1/token")
			if !envDebug {
				assert.Contains(t, output, "Metadata-Token: [REDACTED]")
				assert.Contains(t, output, "/v1/instance")
				assert.Contains(t, output, "debug-response-label")
			}
		})
	}
}

func TestTemplatedTokenRequestKeepsBodyOutOfDebugLogs(t *testing.T) {
	const baseURL = "http://metadata.test"
	const token = "templated-metadata-token-secret"
	for _, tc := range []struct {
		name       string
		pathParams map[string]string
		rawParams  map[string]string
		requestURI string
	}{
		{name: "escaped parameter", pathParams: map[string]string{"endpoint": "token"}, requestURI: "/v1/token"},
		{name: "raw parameter", rawParams: map[string]string{"endpoint": "%74oken?source=raw"}, requestURI: "/v1/%74oken?source=raw"},
		{name: "escaped parameter takes precedence", pathParams: map[string]string{"endpoint": "token"}, rawParams: map[string]string{"endpoint": "instance"}, requestURI: "/v1/token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpClient := &http.Client{}
			httpmock.ActivateNonDefault(httpClient)
			t.Cleanup(httpmock.DeactivateAndReset)
			httpmock.RegisterResponder(http.MethodPut, baseURL+tc.requestURI, httpmock.NewJsonResponderOrPanic(200, []string{token}))

			var logger bufferedLogger
			ctx := context.Background()
			client, err := NewClient(ctx, ClientWithBaseURL(baseURL), ClientWithHTTPClient(httpClient),
				ClientWithoutManagedToken(), ClientWithDebug(), ClientWithLogger(&logger))
			require.NoError(t, err)
			resp, err := client.R(ctx).SetPathParams(tc.pathParams).SetRawPathParams(tc.rawParams).Put("{endpoint}")
			require.NoError(t, err)
			assert.JSONEq(t, `["`+token+`"]`, resp.String())
			assert.NotContains(t, logger.String(), token)
		})
	}
}
