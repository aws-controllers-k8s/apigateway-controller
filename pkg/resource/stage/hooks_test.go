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
	"errors"
	"testing"

	"github.com/aws-controllers-k8s/runtime/pkg/compare"
	ackerr "github.com/aws-controllers-k8s/runtime/pkg/errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	svcsdk "github.com/aws/aws-sdk-go-v2/service/apigateway"
	apigatewaytypes "github.com/aws/aws-sdk-go-v2/service/apigateway/types"
	"github.com/stretchr/testify/assert"

	svcapitypes "github.com/aws-controllers-k8s/apigateway-controller/apis/v1alpha1"
)

func TestUpdateStageInputAccessLogSettings(t *testing.T) {
	destination := aws.String("arn:aws:logs:eu-central-1:123456789012:log-group:access")
	format := aws.String(`{"requestId":"$context.requestId"}`)

	for _, tt := range []struct {
		description      string
		desired          svcapitypes.StageSpec
		latest           svcapitypes.StageSpec
		deltaPaths       []string
		expectedPatchOps []apigatewaytypes.PatchOperation
	}{
		{
			description: "access log settings on a stage without them are set",
			desired: svcapitypes.StageSpec{AccessLogSettings: &svcapitypes.AccessLogSettings{
				DestinationARN: destination, Format: format,
			}},
			latest:     svcapitypes.StageSpec{},
			deltaPaths: []string{"Spec.AccessLogSettings"},
			expectedPatchOps: []apigatewaytypes.PatchOperation{
				{Op: apigatewaytypes.OpReplace, Path: aws.String("/accessLogSettings/destinationArn"), Value: destination},
				{Op: apigatewaytypes.OpReplace, Path: aws.String("/accessLogSettings/format"), Value: format},
			},
		},
		{
			description: "a changed format is patched",
			desired: svcapitypes.StageSpec{AccessLogSettings: &svcapitypes.AccessLogSettings{
				DestinationARN: destination, Format: aws.String("$context.requestId"),
			}},
			latest: svcapitypes.StageSpec{AccessLogSettings: &svcapitypes.AccessLogSettings{
				DestinationARN: destination, Format: format,
			}},
			deltaPaths: []string{"Spec.AccessLogSettings.Format"},
			expectedPatchOps: []apigatewaytypes.PatchOperation{
				{Op: apigatewaytypes.OpReplace, Path: aws.String("/accessLogSettings/destinationArn"), Value: destination},
				{Op: apigatewaytypes.OpReplace, Path: aws.String("/accessLogSettings/format"), Value: aws.String("$context.requestId")},
			},
		},
		{
			description: "access log settings removed from the spec are removed",
			desired:     svcapitypes.StageSpec{},
			latest: svcapitypes.StageSpec{AccessLogSettings: &svcapitypes.AccessLogSettings{
				DestinationARN: destination, Format: format,
			}},
			deltaPaths: []string{"Spec.AccessLogSettings"},
			expectedPatchOps: []apigatewaytypes.PatchOperation{
				{Op: apigatewaytypes.OpRemove, Path: aws.String("/accessLogSettings")},
			},
		},
		{
			description:      "no delta produces no patch operations",
			desired:          svcapitypes.StageSpec{AccessLogSettings: &svcapitypes.AccessLogSettings{DestinationARN: destination, Format: format}},
			latest:           svcapitypes.StageSpec{AccessLogSettings: &svcapitypes.AccessLogSettings{DestinationARN: destination, Format: format}},
			deltaPaths:       []string{},
			expectedPatchOps: nil,
		},
	} {
		t.Run(tt.description, func(t *testing.T) {
			delta := compare.NewDelta()
			for _, p := range tt.deltaPaths {
				delta.Add(p, nil, nil)
			}
			desired := &resource{ko: &svcapitypes.Stage{Spec: tt.desired}}
			latest := &resource{ko: &svcapitypes.Stage{Spec: tt.latest}}
			input := &svcsdk.UpdateStageInput{}

			updateStageInput(desired, latest, input, delta)

			assert.Equal(t, tt.expectedPatchOps, input.PatchOperations)
		})
	}
}

func TestValidateAccessLogSettings(t *testing.T) {
	destination := aws.String("arn:aws:logs:eu-central-1:123456789012:log-group:access")
	format := aws.String("$context.requestId")

	for _, tt := range []struct {
		description string
		settings    *svcapitypes.AccessLogSettings
		terminal    bool
	}{
		{"no settings", nil, false},
		{"destination and format", &svcapitypes.AccessLogSettings{DestinationARN: destination, Format: format}, false},
		{"destination only", &svcapitypes.AccessLogSettings{DestinationARN: destination}, true},
		{"format only", &svcapitypes.AccessLogSettings{Format: format}, true},
		{"empty", &svcapitypes.AccessLogSettings{}, true},
		{"empty strings", &svcapitypes.AccessLogSettings{DestinationARN: aws.String(""), Format: aws.String("")}, true},
		{"empty destination", &svcapitypes.AccessLogSettings{DestinationARN: aws.String(""), Format: format}, true},
		{"empty format", &svcapitypes.AccessLogSettings{DestinationARN: destination, Format: aws.String("")}, true},
	} {
		t.Run(tt.description, func(t *testing.T) {
			err := validateAccessLogSettings(tt.settings)
			if !tt.terminal {
				assert.NoError(t, err)
				return
			}
			var terminal *ackerr.TerminalError
			assert.True(t, errors.As(err, &terminal))
		})
	}
}
