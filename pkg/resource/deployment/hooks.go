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

package deployment

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws-controllers-k8s/runtime/pkg/compare"
	ackrequeue "github.com/aws-controllers-k8s/runtime/pkg/requeue"
	svcsdk "github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/smithy-go"

	"github.com/aws-controllers-k8s/apigateway-controller/pkg/util/patch"
)

func updateDeploymentInput(desired *resource, input *svcsdk.UpdateDeploymentInput, delta *compare.Delta) {
	desiredSpec := desired.ko.Spec

	var patchSet patch.Set
	if delta.DifferentAt("Spec.Description") {
		patchSet.Replace("/description", desiredSpec.Description)
	}

	input.PatchOperations = patchSet.GetPatchOperations()
}

// requeueWaitIntegrations is how long to wait before retrying a
// CreateDeployment while some methods have no integration yet.
const requeueWaitIntegrations = 15 * time.Second

// requeueIfIntegrationsNotReady returns a requeue error when CreateDeployment
// failed with "No integration defined for method", and nil otherwise. The
// requeue error does not wrap the API error, since the terminal check unwraps
// it and would still fire.
func requeueIfIntegrationsNotReady(err error) error {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) ||
		apiErr.ErrorCode() != "BadRequestException" ||
		!strings.Contains(apiErr.ErrorMessage(), "No integration defined for method") {
		return nil
	}
	return ackrequeue.NeededAfter(
		fmt.Errorf("waiting for the API's integrations: %s", apiErr.ErrorMessage()),
		requeueWaitIntegrations,
	)
}
