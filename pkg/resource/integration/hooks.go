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
	"strconv"
	"strings"
	"time"

	"github.com/aws-controllers-k8s/runtime/pkg/compare"
	ackrequeue "github.com/aws-controllers-k8s/runtime/pkg/requeue"
	"github.com/aws/aws-sdk-go-v2/aws"
	svcsdk "github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/smithy-go"

	svcapitypes "github.com/aws-controllers-k8s/apigateway-controller/apis/v1alpha1"
	"github.com/aws-controllers-k8s/apigateway-controller/pkg/util/patch"
)

func updateIntegrationInput(desired, latest *resource, input *svcsdk.UpdateIntegrationInput, delta *compare.Delta) {
	latestSpec := latest.ko.Spec
	desiredSpec := desired.ko.Spec

	var patchSet patch.Set
	if delta.DifferentAt("Spec.CacheKeyParameters") {
		patchSet.ForSlice("/cacheKeyParameters", latestSpec.CacheKeyParameters, desiredSpec.CacheKeyParameters)
	}
	if delta.DifferentAt("Spec.CacheNamespace") {
		patchSet.Replace("/cacheNamespace", desiredSpec.CacheNamespace)
	}
	if delta.DifferentAt("Spec.ConnectionID") {
		patchSet.Replace("/connectionId", desiredSpec.ConnectionID)
	}
	if delta.DifferentAt("Spec.ConnectionType") {
		patchSet.Replace("/connectionType", desiredSpec.ConnectionType)
	}
	if delta.DifferentAt("Spec.ContentHandling") {
		patchSet.Replace("/contentHandling", desiredSpec.ContentHandling)
	}
	// In UpdateIntegration, /httpMethod is the integration's HTTP method.
	// Spec.HTTPMethod identifies the method request and is immutable.
	if delta.DifferentAt("Spec.IntegrationHTTPMethod") {
		patchSet.Replace("/httpMethod", desiredSpec.IntegrationHTTPMethod)
	}
	if delta.DifferentAt("Spec.IntegrationTarget") {
		patchSet.Replace("/integrationTarget", desiredSpec.IntegrationTarget)
	}
	if delta.DifferentAt("Spec.PassthroughBehavior") {
		patchSet.Replace("/passthroughBehavior", desiredSpec.PassthroughBehavior)
	}
	if delta.DifferentAt("Spec.RequestParameters") {
		patchSet.ForMap("/requestParameters", latestSpec.RequestParameters, desiredSpec.RequestParameters, true)
	}
	if delta.DifferentAt("Spec.RequestTemplates") {
		patchSet.ForMap("/requestTemplates", latestSpec.RequestTemplates, desiredSpec.RequestTemplates, true)
	}
	if delta.DifferentAt("Spec.ResponseTransferMode") {
		patchSet.Replace("/responseTransferMode", desiredSpec.ResponseTransferMode)
	}
	if delta.DifferentAt("Spec.TimeoutInMillis") {
		var val *string
		if desiredSpec.TimeoutInMillis != nil {
			val = aws.String(strconv.FormatInt(*desiredSpec.TimeoutInMillis, 10))
		}
		patchSet.Replace("/timeoutInMillis", val)
	}
	if delta.DifferentAt("Spec.TLSConfig.InsecureSkipVerification") {
		var val *string
		if desiredSpec.TLSConfig != nil && desiredSpec.TLSConfig.InsecureSkipVerification != nil {
			val = aws.String(strconv.FormatBool(*desiredSpec.TLSConfig.InsecureSkipVerification))
		}
		patchSet.Replace("/tlsConfig/insecureSkipVerification", val)
	}

	if delta.DifferentAt("Spec.URI") {
		patchSet.Replace("/uri", desiredSpec.URI)
	}
	input.PatchOperations = patchSet.GetPatchOperations()
}

func customPreCompare(a, b *resource) {
	// An unset integrationHTTPMethod is left unmanaged: UpdateIntegration
	// rejects a valueless /httpMethod replace, and CRs that predate this
	// field being compared (or adopt-or-create specs that omit it) must not
	// go Terminal. API Gateway also stores the method upper-cased, so a
	// case-only difference is not drift.
	if a.ko.Spec.IntegrationHTTPMethod == nil {
		b.ko.Spec.IntegrationHTTPMethod = nil
	} else if b.ko.Spec.IntegrationHTTPMethod != nil &&
		strings.EqualFold(*a.ko.Spec.IntegrationHTTPMethod, *b.ko.Spec.IntegrationHTTPMethod) {
		b.ko.Spec.IntegrationHTTPMethod = a.ko.Spec.IntegrationHTTPMethod
	}
	// API Gateway fills these in when they are omitted, and UpdateIntegration
	// rejects a valueless replace for each of them, so an unset desired value
	// is left unmanaged.
	if a.ko.Spec.CacheNamespace == nil {
		b.ko.Spec.CacheNamespace = nil
	}
	if a.ko.Spec.ConnectionType == nil {
		b.ko.Spec.ConnectionType = nil
	}
	if a.ko.Spec.PassthroughBehavior == nil {
		b.ko.Spec.PassthroughBehavior = nil
	}
	if a.ko.Spec.ResponseTransferMode == nil {
		b.ko.Spec.ResponseTransferMode = nil
	}
	if a.ko.Spec.TimeoutInMillis == nil {
		b.ko.Spec.TimeoutInMillis = nil
	}
	if a.ko.Spec.RequestTemplates == nil && b.ko.Spec.RequestTemplates != nil {
		a.ko.Spec.RequestTemplates = map[string]*string{}
	} else if a.ko.Spec.RequestTemplates != nil && b.ko.Spec.RequestTemplates == nil {
		b.ko.Spec.RequestTemplates = map[string]*string{}
	}
	if a.ko.Spec.RequestParameters == nil && b.ko.Spec.RequestParameters != nil {
		a.ko.Spec.RequestParameters = map[string]*string{}
	} else if a.ko.Spec.RequestParameters != nil && b.ko.Spec.RequestParameters == nil {
		b.ko.Spec.RequestParameters = map[string]*string{}
	}
	if a.ko.Spec.TLSConfig == nil && b.ko.Spec.TLSConfig != nil {
		a.ko.Spec.TLSConfig = &svcapitypes.TLSConfig{}
	} else if a.ko.Spec.TLSConfig != nil && b.ko.Spec.TLSConfig == nil {
		b.ko.Spec.TLSConfig = &svcapitypes.TLSConfig{}
	}
}

// requeueWaitMethod is how long to wait before retrying a PutIntegration that
// failed because its method does not exist yet.
const requeueWaitMethod = 10 * time.Second

// requeueIfMethodNotFound returns a requeue error when PutIntegration failed
// with "Invalid Method identifier specified", and nil otherwise. The requeue
// error does not wrap the API error, since the terminal check unwraps it and
// would still fire.
func requeueIfMethodNotFound(err error) error {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) ||
		apiErr.ErrorCode() != "NotFoundException" ||
		!strings.Contains(apiErr.ErrorMessage(), "Invalid Method identifier specified") {
		return nil
	}
	return ackrequeue.NeededAfter(
		fmt.Errorf("waiting for the method: %s", apiErr.ErrorMessage()),
		requeueWaitMethod,
	)
}
