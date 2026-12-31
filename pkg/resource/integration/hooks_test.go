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

package integration

import (
	"errors"
	"fmt"
	"testing"

	"github.com/aws-controllers-k8s/runtime/pkg/compare"
	ackerr "github.com/aws-controllers-k8s/runtime/pkg/errors"
	ackrequeue "github.com/aws-controllers-k8s/runtime/pkg/requeue"
	"github.com/aws/aws-sdk-go-v2/aws"
	svcsdk "github.com/aws/aws-sdk-go-v2/service/apigateway"
	apigatewaytypes "github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/aws/smithy-go"
	"github.com/stretchr/testify/assert"

	svcapitypes "github.com/aws-controllers-k8s/apigateway-controller/apis/v1alpha1"
)

func TestUpdateIntegrationInput(t *testing.T) {
	for _, tt := range []struct {
		description      string
		desired          svcapitypes.IntegrationSpec
		latest           svcapitypes.IntegrationSpec
		deltaPaths       []string
		expectedPatchOps []apigatewaytypes.PatchOperation
	}{
		{
			description: "integrationTarget change is patched",
			desired:     svcapitypes.IntegrationSpec{IntegrationTarget: aws.String("arn:listener-new")},
			latest:      svcapitypes.IntegrationSpec{IntegrationTarget: aws.String("arn:listener-old")},
			deltaPaths:  []string{"Spec.IntegrationTarget"},
			expectedPatchOps: []apigatewaytypes.PatchOperation{
				{
					Op:    apigatewaytypes.OpReplace,
					Path:  aws.String("/integrationTarget"),
					Value: aws.String("arn:listener-new"),
				},
			},
		},
		{
			description: "responseTransferMode change is patched",
			desired:     svcapitypes.IntegrationSpec{ResponseTransferMode: aws.String("STREAM")},
			latest:      svcapitypes.IntegrationSpec{ResponseTransferMode: aws.String("BUFFERED")},
			deltaPaths:  []string{"Spec.ResponseTransferMode"},
			expectedPatchOps: []apigatewaytypes.PatchOperation{
				{
					Op:    apigatewaytypes.OpReplace,
					Path:  aws.String("/responseTransferMode"),
					Value: aws.String("STREAM"),
				},
			},
		},
		{
			description: "integrationHTTPMethod change patches /httpMethod",
			desired:     svcapitypes.IntegrationSpec{HTTPMethod: aws.String("GET"), IntegrationHTTPMethod: aws.String("POST")},
			latest:      svcapitypes.IntegrationSpec{HTTPMethod: aws.String("GET"), IntegrationHTTPMethod: aws.String("GET")},
			deltaPaths:  []string{"Spec.IntegrationHTTPMethod"},
			expectedPatchOps: []apigatewaytypes.PatchOperation{
				{
					Op:    apigatewaytypes.OpReplace,
					Path:  aws.String("/httpMethod"),
					Value: aws.String("POST"),
				},
			},
		},
		{
			description:      "httpMethod delta does not patch the integration method",
			desired:          svcapitypes.IntegrationSpec{HTTPMethod: aws.String("GET"), IntegrationHTTPMethod: aws.String("POST")},
			latest:           svcapitypes.IntegrationSpec{HTTPMethod: aws.String("POST"), IntegrationHTTPMethod: aws.String("POST")},
			deltaPaths:       []string{"Spec.HTTPMethod"},
			expectedPatchOps: nil,
		},
		{
			description:      "no delta produces no patch operations",
			desired:          svcapitypes.IntegrationSpec{IntegrationTarget: aws.String("arn:listener")},
			latest:           svcapitypes.IntegrationSpec{IntegrationTarget: aws.String("arn:listener")},
			deltaPaths:       []string{},
			expectedPatchOps: nil,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			delta := compare.NewDelta()
			for _, p := range tt.deltaPaths {
				delta.Add(p, nil, nil)
			}
			desired := &resource{ko: &svcapitypes.Integration{Spec: tt.desired}}
			latest := &resource{ko: &svcapitypes.Integration{Spec: tt.latest}}
			input := &svcsdk.UpdateIntegrationInput{}

			updateIntegrationInput(desired, latest, input, delta)

			assert.Equal(t, tt.expectedPatchOps, input.PatchOperations)
		})
	}
}

func TestNewResourceDeltaServerDefaults(t *testing.T) {
	// What GetIntegration returns for an HTTP_PROXY integration created with
	// none of the server-defaulted fields set.
	serverDefaulted := svcapitypes.IntegrationSpec{
		Type:                 aws.String("HTTP_PROXY"),
		URI:                  aws.String("https://example.com/"),
		CacheNamespace:       aws.String("abc123"),
		ConnectionType:       aws.String("INTERNET"),
		PassthroughBehavior:  aws.String("WHEN_NO_MATCH"),
		ResponseTransferMode: aws.String("BUFFERED"),
		TimeoutInMillis:      aws.Int64(29000),
	}

	for _, tt := range []struct {
		description string
		desired     svcapitypes.IntegrationSpec
		expected    []string
	}{
		{
			description: "unset server-defaulted fields are not drift",
			desired: svcapitypes.IntegrationSpec{
				Type: aws.String("HTTP_PROXY"),
				URI:  aws.String("https://example.com/"),
			},
			expected: nil,
		},
		{
			description: "a set server-defaulted field that differs is drift",
			desired: svcapitypes.IntegrationSpec{
				Type:            aws.String("HTTP_PROXY"),
				URI:             aws.String("https://example.com/"),
				TimeoutInMillis: aws.Int64(10000),
			},
			expected: []string{"Spec.TimeoutInMillis"},
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			latestSpec := serverDefaulted
			desired := &resource{ko: &svcapitypes.Integration{Spec: tt.desired}}
			latest := &resource{ko: &svcapitypes.Integration{Spec: latestSpec}}

			delta := newResourceDelta(desired, latest)

			assert.Len(t, delta.Differences, len(tt.expected))
			for _, p := range tt.expected {
				assert.True(t, delta.DifferentAt(p), p)
			}
		})
	}
}

func TestRequeueIfMethodNotFound(t *testing.T) {
	methodMissing := &smithy.GenericAPIError{Code: "NotFoundException", Message: "Invalid Method identifier specified"}

	tests := []struct {
		name    string
		err     error
		requeue bool
	}{
		{"nil", nil, false},
		{"method missing", methodMissing, true},
		{"method missing, wrapped", fmt.Errorf("create: %w", methodMissing), true},
		{"resource missing", &smithy.GenericAPIError{Code: "NotFoundException", Message: "Invalid Resource identifier specified"}, false},
		{"bad request", &smithy.GenericAPIError{Code: "BadRequestException", Message: "Invalid ResponseTransferMode specified."}, false},
		{"throttled", &smithy.GenericAPIError{Code: "TooManyRequestsException", Message: "Too Many Requests"}, false},
		{"not an API error", errors.New("boom"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := requeueIfMethodNotFound(tt.err)
			if !tt.requeue {
				assert.Nil(t, got)
				return
			}
			var rq *ackrequeue.RequeueNeededAfter
			assert.True(t, errors.As(got, &rq))
			assert.Equal(t, requeueWaitMethod, rq.Duration())
			// Must not unwrap to the API error, or the terminal check still fires.
			_, isAWS := ackerr.AWSError(got)
			assert.False(t, isAWS)
			var apiErr smithy.APIError
			assert.False(t, errors.As(got, &apiErr))
		})
	}
}
