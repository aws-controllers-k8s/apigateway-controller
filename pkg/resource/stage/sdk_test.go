// Copyright Amazon.com Inc. or its affiliates. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License"). You may
// not use this file except in compliance with the License. A copy of the
// License is located at
//
//     http://aws.amazon.com/apache2.0/
//
// or in the "license" file accompanying this file. This file is distributed
// on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either
// express or implied. See the License for the specific language governing
// permissions and limitations under the License.

package stage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	ackv1alpha1 "github.com/aws-controllers-k8s/runtime/apis/core/v1alpha1"
	ackerr "github.com/aws-controllers-k8s/runtime/pkg/errors"
	ackmetrics "github.com/aws-controllers-k8s/runtime/pkg/metrics"
	"github.com/aws/aws-sdk-go-v2/aws"
	svcsdk "github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	svcapitypes "github.com/aws-controllers-k8s/apigateway-controller/apis/v1alpha1"
)

// fakeHTTPClient returns a canned response body and records the request body.
type fakeHTTPClient struct {
	body        string
	requestBody string
	calls       int
}

func (c *fakeHTTPClient) Do(req *http.Request) (*http.Response, error) {
	c.calls++
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		c.requestBody = string(b)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(c.body)),
		Request:    req,
	}, nil
}

func newTestResourceManager(httpClient *fakeHTTPClient) *resourceManager {
	cfg := aws.Config{
		Region:      "us-west-2",
		Credentials: aws.AnonymousCredentials{},
		HTTPClient:  httpClient,
	}
	return &resourceManager{
		metrics: ackmetrics.NewMetrics("apigateway"),
		sdkapi:  svcsdk.NewFromConfig(cfg),
	}
}

func newDesiredStage(settings *svcapitypes.AccessLogSettings) *resource {
	return &resource{ko: &svcapitypes.Stage{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: svcapitypes.StageSpec{
			RestAPIID:         aws.String("api-id"),
			DeploymentID:      aws.String("deployment-id"),
			StageName:         aws.String("test"),
			AccessLogSettings: settings,
		},
	}}
}

func syncedCondition(r *resource) *ackv1alpha1.Condition {
	for _, c := range r.ko.Status.Conditions {
		if c.Type == ackv1alpha1.ConditionTypeResourceSynced {
			return c
		}
	}
	return nil
}

func TestSdkCreateAccessLogSettings(t *testing.T) {
	settings := &svcapitypes.AccessLogSettings{
		DestinationARN: aws.String("arn:aws:logs:us-west-2:123456789012:log-group:access"),
		Format:         aws.String("$context.requestId"),
	}
	createResponse := `{"stageName":"test","deploymentId":"deployment-id"}`

	t.Run("settings are kept and the stage is marked not synced", func(t *testing.T) {
		httpClient := &fakeHTTPClient{body: createResponse}
		created, err := newTestResourceManager(httpClient).sdkCreate(context.Background(), newDesiredStage(settings))

		require.NoError(t, err)
		assert.Equal(t, settings, created.ko.Spec.AccessLogSettings)
		synced := syncedCondition(created)
		require.NotNil(t, synced)
		assert.Equal(t, corev1.ConditionFalse, synced.Status)
	})

	t.Run("a stage without settings is not marked", func(t *testing.T) {
		httpClient := &fakeHTTPClient{body: createResponse}
		created, err := newTestResourceManager(httpClient).sdkCreate(context.Background(), newDesiredStage(nil))

		require.NoError(t, err)
		assert.Nil(t, created.ko.Spec.AccessLogSettings)
		assert.Nil(t, syncedCondition(created))
	})

	t.Run("incomplete settings are rejected before CreateStage", func(t *testing.T) {
		httpClient := &fakeHTTPClient{body: createResponse}
		_, err := newTestResourceManager(httpClient).sdkCreate(
			context.Background(),
			newDesiredStage(&svcapitypes.AccessLogSettings{DestinationARN: settings.DestinationARN}),
		)

		var terminal *ackerr.TerminalError
		assert.True(t, errors.As(err, &terminal))
		assert.Zero(t, httpClient.calls)
	})
}

func TestSdkFindCopiesAccessLogSettingsToStatus(t *testing.T) {
	httpClient := &fakeHTTPClient{body: `{"stageName":"test","deploymentId":"deployment-id",
		"accessLogSettings":{"destinationArn":"arn:aws:logs:us-west-2:123456789012:log-group:access","format":"$context.requestId"}}`}

	latest, err := newTestResourceManager(httpClient).sdkFind(context.Background(), newDesiredStage(nil))

	require.NoError(t, err)
	expected := &svcapitypes.AccessLogSettings{
		DestinationARN: aws.String("arn:aws:logs:us-west-2:123456789012:log-group:access"),
		Format:         aws.String("$context.requestId"),
	}
	assert.Equal(t, expected, latest.ko.Spec.AccessLogSettings)
	assert.Equal(t, expected, latest.ko.Status.ObservedAccessLogSettings)
	assert.NotSame(t, latest.ko.Spec.AccessLogSettings, latest.ko.Status.ObservedAccessLogSettings)
}

func TestSdkUpdateAccessLogSettings(t *testing.T) {
	settings := &svcapitypes.AccessLogSettings{
		DestinationARN: aws.String("arn:aws:logs:us-west-2:123456789012:log-group:access"),
		Format:         aws.String("$context.requestId"),
	}
	withSettings := `{"stageName":"test","deploymentId":"deployment-id",
		"accessLogSettings":{"destinationArn":"arn:aws:logs:us-west-2:123456789012:log-group:access","format":"$context.requestId"}}`
	withoutSettings := `{"stageName":"test","deploymentId":"deployment-id"}`

	t.Run("settings are added and copied to the status", func(t *testing.T) {
		httpClient := &fakeHTTPClient{body: withSettings}
		desired, latest := newDesiredStage(settings), newDesiredStage(nil)

		updated, err := newTestResourceManager(httpClient).sdkUpdate(
			context.Background(), desired, latest, newResourceDelta(desired, latest))

		require.NoError(t, err)
		assert.Contains(t, httpClient.requestBody, `"path":"/accessLogSettings/destinationArn"`)
		assert.Contains(t, httpClient.requestBody, `"path":"/accessLogSettings/format"`)
		assert.Equal(t, settings, updated.ko.Spec.AccessLogSettings)
		assert.Equal(t, settings, updated.ko.Status.ObservedAccessLogSettings)
	})

	t.Run("settings removed from the spec are removed", func(t *testing.T) {
		httpClient := &fakeHTTPClient{body: withoutSettings}
		desired, latest := newDesiredStage(nil), newDesiredStage(settings)

		updated, err := newTestResourceManager(httpClient).sdkUpdate(
			context.Background(), desired, latest, newResourceDelta(desired, latest))

		require.NoError(t, err)
		assert.Contains(t, httpClient.requestBody, `{"op":"remove","path":"/accessLogSettings"}`)
		assert.Nil(t, updated.ko.Spec.AccessLogSettings)
		assert.Nil(t, updated.ko.Status.ObservedAccessLogSettings)
	})

	t.Run("incomplete settings are rejected before UpdateStage", func(t *testing.T) {
		httpClient := &fakeHTTPClient{body: withSettings}
		desired := newDesiredStage(&svcapitypes.AccessLogSettings{DestinationARN: settings.DestinationARN})
		latest := newDesiredStage(settings)

		_, err := newTestResourceManager(httpClient).sdkUpdate(
			context.Background(), desired, latest, newResourceDelta(desired, latest))

		var terminal *ackerr.TerminalError
		assert.True(t, errors.As(err, &terminal))
		assert.Zero(t, httpClient.calls)
	})
}
