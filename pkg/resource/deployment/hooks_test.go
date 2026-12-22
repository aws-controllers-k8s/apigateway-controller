// Copyright Amazon.com Inc. or its affiliates. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License"). You may
// not use this file except in compliance with the License. A copy of the
// License is located at
//
//	http://aws.amazon.com/apache2.0/
//
// or in the "license" file accompanying this file. This file is distributed
// on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either
// express or implied. See the License for the specific language governing
// permissions and limitations under the License.
package deployment

import (
	"errors"
	"fmt"
	"testing"

	ackerr "github.com/aws-controllers-k8s/runtime/pkg/errors"
	ackrequeue "github.com/aws-controllers-k8s/runtime/pkg/requeue"
	"github.com/aws/smithy-go"
	"github.com/stretchr/testify/assert"
)

func TestRequeueIfIntegrationsNotReady(t *testing.T) {
	notReady := &smithy.GenericAPIError{Code: "BadRequestException", Message: "No integration defined for method"}

	tests := []struct {
		name    string
		err     error
		requeue bool
	}{
		{"nil", nil, false},
		{"missing integration", notReady, true},
		{"missing integration, wrapped", fmt.Errorf("create: %w", notReady), true},
		{"other bad request", &smithy.GenericAPIError{Code: "BadRequestException", Message: "Invalid stage identifier specified"}, false},
		{"throttled", &smithy.GenericAPIError{Code: "TooManyRequestsException", Message: "Too Many Requests"}, false},
		{"not an API error", errors.New("boom"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := requeueIfIntegrationsNotReady(tt.err)
			if !tt.requeue {
				assert.Nil(t, got)
				return
			}
			var rq *ackrequeue.RequeueNeededAfter
			assert.True(t, errors.As(got, &rq))
			assert.Equal(t, requeueWaitIntegrations, rq.Duration())
			// Must not unwrap to the API error, or the terminal check still fires.
			_, isAWS := ackerr.AWSError(got)
			assert.False(t, isAWS)
			var apiErr smithy.APIError
			assert.False(t, errors.As(got, &apiErr))
		})
	}
}
