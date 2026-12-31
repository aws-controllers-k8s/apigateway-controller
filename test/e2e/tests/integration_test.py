# Copyright Amazon.com Inc. or its affiliates. All Rights Reserved.
#
# Licensed under the Apache License, Version 2.0 (the "License"). You may
# not use this file except in compliance with the License. A copy of the
# License is located at
#
#	 http://aws.amazon.com/apache2.0/
#
# or in the "license" file accompanying this file. This file is distributed
# on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either
# express or implied. See the License for the specific language governing
# permissions and limitations under the License.

"""Integration tests for the Integration resource
"""

import logging
import time
from typing import Dict, Tuple
from functools import partial

import boto3
import pytest
from acktest.k8s import condition
from acktest.k8s import resource as k8s
from acktest.resources import random_suffix_name
from e2e import service_marker, CRD_GROUP, CRD_VERSION, SERVICE_NAME, load_apigateway_resource
from e2e.replacement_values import REPLACEMENT_VALUES
from e2e.common.waiter import wait_until_deleted, safe_get
from .rest_api_test import simple_rest_api
from .resource_test import simple_resource

INTEGRATION_RESOURCE_PLURAL = "integrations"
MODIFY_WAIT_AFTER_SECONDS = 60


@pytest.fixture(scope='module')
def apigateway_client():
    return boto3.client(SERVICE_NAME)


@pytest.fixture(scope='module')
def simple_integration(simple_resource, apigateway_client) -> Tuple[k8s.CustomResourceReference, Dict, Dict]:
    integration_name = random_suffix_name('simple-integration', 32)

    replacements = REPLACEMENT_VALUES.copy()
    replacements['INTEGRATION_NAME'] = integration_name
    (ref, resource_cr, rest_api_cr, resource_query) = simple_resource
    replacements['REST_API_REF_NAME'] = rest_api_cr['metadata']['name']
    replacements['RESOURCE_REF_NAME'] = resource_cr['metadata']['name']

    resource_data = load_apigateway_resource(
        'integration_simple',
        additional_replacements=replacements,
    )
    logging.debug(resource_data)
    resource_query = {**resource_query, **{'httpMethod': 'GET'}}
    apigateway_client.put_method(**resource_query, authorizationType='AWS_IAM')

    ref = k8s.CustomResourceReference(
        CRD_GROUP, CRD_VERSION, INTEGRATION_RESOURCE_PLURAL,
        integration_name, namespace='default',
    )

    k8s.create_custom_resource(ref, resource_data)

    cr = k8s.wait_resource_consumed_by_controller(
        ref, wait_periods=60)  # Increased timeout

    assert cr is not None
    assert k8s.get_resource_exists(ref)

    yield ref, cr, resource_query, rest_api_cr

    _, deleted = k8s.delete_custom_resource(ref, 10, 30)
    assert deleted
    wait_until_deleted(partial(apigateway_client.get_integration, **resource_query))
    apigateway_client.delete_method(**resource_query)


def _create_integration(simple_resource, apigateway_client, template, http_method, exists_in_aws=False):
    integration_name = random_suffix_name('integration', 32)

    replacements = REPLACEMENT_VALUES.copy()
    replacements['INTEGRATION_NAME'] = integration_name
    (_, resource_cr, rest_api_cr, resource_query) = simple_resource
    replacements['REST_API_REF_NAME'] = rest_api_cr['metadata']['name']
    replacements['RESOURCE_REF_NAME'] = resource_cr['metadata']['name']

    resource_data = load_apigateway_resource(template, additional_replacements=replacements)
    logging.debug(resource_data)
    resource_query = {**resource_query, 'httpMethod': http_method}
    apigateway_client.put_method(**resource_query, authorizationType='NONE')
    if exists_in_aws:
        apigateway_client.put_integration(
            **resource_query, type='HTTP_PROXY', integrationHttpMethod=http_method,
            uri=f'https://{integration_name}.com')

    ref = k8s.CustomResourceReference(
        CRD_GROUP, CRD_VERSION, INTEGRATION_RESOURCE_PLURAL,
        integration_name, namespace='default',
    )
    k8s.create_custom_resource(ref, resource_data)
    cr = k8s.wait_resource_consumed_by_controller(ref, wait_periods=60)
    assert cr is not None
    return ref, resource_query


def _delete_integration(ref, resource_query, apigateway_client):
    _, deleted = k8s.delete_custom_resource(ref, 10, 30)
    assert deleted
    wait_until_deleted(partial(apigateway_client.get_integration, **resource_query))
    apigateway_client.delete_method(**resource_query)


@pytest.fixture(scope='module')
def http_backend_method_integration(simple_resource, apigateway_client):
    ref, resource_query = _create_integration(
        simple_resource, apigateway_client, 'integration_http_backend_method', 'PUT')
    yield ref, resource_query
    _delete_integration(ref, resource_query, apigateway_client)


@pytest.fixture(scope='module')
def mock_integration(simple_resource, apigateway_client):
    ref, resource_query = _create_integration(
        simple_resource, apigateway_client, 'integration_mock', 'OPTIONS')
    yield ref, resource_query
    _delete_integration(ref, resource_query, apigateway_client)


@pytest.fixture(scope='module')
def minimal_integration(simple_resource, apigateway_client):
    ref, resource_query = _create_integration(
        simple_resource, apigateway_client, 'integration_minimal', 'DELETE')
    yield ref, resource_query
    _delete_integration(ref, resource_query, apigateway_client)


@pytest.fixture(scope='module')
def adopted_integration(simple_resource, apigateway_client):
    ref, resource_query = _create_integration(
        simple_resource, apigateway_client, 'integration_minimal_adopt', 'PATCH', exists_in_aws=True)
    yield ref, resource_query
    _delete_integration(ref, resource_query, apigateway_client)


@pytest.fixture(scope='module')
def integration_before_method(simple_resource, apigateway_client):
    integration_name = random_suffix_name('integration', 32)

    replacements = REPLACEMENT_VALUES.copy()
    replacements['INTEGRATION_NAME'] = integration_name
    (_, resource_cr, rest_api_cr, resource_query) = simple_resource
    replacements['REST_API_REF_NAME'] = rest_api_cr['metadata']['name']
    replacements['RESOURCE_REF_NAME'] = resource_cr['metadata']['name']

    resource_data = load_apigateway_resource('integration_before_method', additional_replacements=replacements)
    resource_query = {**resource_query, 'httpMethod': 'HEAD'}

    # No put_method here: the test creates the method after the Integration.
    ref = k8s.CustomResourceReference(
        CRD_GROUP, CRD_VERSION, INTEGRATION_RESOURCE_PLURAL,
        integration_name, namespace='default',
    )
    k8s.create_custom_resource(ref, resource_data)
    cr = k8s.wait_resource_consumed_by_controller(ref, wait_periods=60)
    assert cr is not None

    yield ref, resource_query

    _delete_integration(ref, resource_query, apigateway_client)


def _assert_synced(ref):
    assert k8s.wait_on_condition(
        ref, condition.CONDITION_TYPE_RESOURCE_SYNCED, "True", wait_periods=10)


@service_marker
class TestIntegrationHTTPMethod:
    def test_backend_method_differs_from_request_method(self, http_backend_method_integration, apigateway_client):
        (ref, resource_query) = http_backend_method_integration
        get_integration = partial(apigateway_client.get_integration, **resource_query)

        _assert_synced(ref)
        assert get_integration()['httpMethod'] == 'POST'

        k8s.patch_custom_resource(ref, {'spec': {'timeoutInMillis': 2000}})
        time.sleep(MODIFY_WAIT_AFTER_SECONDS)

        _assert_synced(ref)
        aws_resource = get_integration()
        assert aws_resource['timeoutInMillis'] == 2000
        assert aws_resource['httpMethod'] == 'POST'

    def test_mock_integration(self, mock_integration, apigateway_client):
        (ref, resource_query) = mock_integration
        get_integration = partial(apigateway_client.get_integration, **resource_query)

        _assert_synced(ref)

        request_templates = {'application/json': '{"statusCode": 204}'}
        k8s.patch_custom_resource(ref, {'spec': {'requestTemplates': request_templates}})
        time.sleep(MODIFY_WAIT_AFTER_SECONDS)

        _assert_synced(ref)
        assert get_integration()['requestTemplates'] == request_templates


# Fields API Gateway fills in when PutIntegration omits them.
SERVER_DEFAULTED_FIELDS = (
    'cacheNamespace', 'connectionType', 'passthroughBehavior', 'responseTransferMode', 'timeoutInMillis',
)


@service_marker
class TestIntegrationServerDefaults:
    def test_spec_without_server_defaults(self, minimal_integration, apigateway_client):
        (ref, resource_query) = minimal_integration
        get_integration = partial(apigateway_client.get_integration, **resource_query)

        _assert_synced(ref)
        before = get_integration()

        # Drop the values the controller wrote back after create, as a
        # full-spec replace would.
        k8s.patch_custom_resource(ref, {'spec': {field: None for field in SERVER_DEFAULTED_FIELDS}})
        time.sleep(MODIFY_WAIT_AFTER_SECONDS)

        _assert_synced(ref)
        assert k8s.get_resource_condition(ref, condition.CONDITION_TYPE_TERMINAL) is None
        after = get_integration()
        assert {f: after.get(f) for f in SERVER_DEFAULTED_FIELDS} == {f: before.get(f) for f in SERVER_DEFAULTED_FIELDS}

    def test_adopt_with_minimal_spec(self, adopted_integration, apigateway_client):
        (ref, resource_query) = adopted_integration
        get_integration = partial(apigateway_client.get_integration, **resource_query)

        _assert_synced(ref)
        assert k8s.get_resource_condition(ref, condition.CONDITION_TYPE_TERMINAL) is None

        k8s.patch_custom_resource(ref, {'spec': {'timeoutInMillis': 2000}})
        time.sleep(MODIFY_WAIT_AFTER_SECONDS)

        _assert_synced(ref)
        aws_resource = get_integration()
        assert aws_resource['timeoutInMillis'] == 2000
        assert aws_resource['passthroughBehavior'] == 'WHEN_NO_MATCH'


@service_marker
class TestIntegrationCreateOrdering:
    def test_integration_before_method(self, integration_before_method, apigateway_client):
        (ref, resource_query) = integration_before_method

        assert k8s.wait_on_condition(
            ref, condition.CONDITION_TYPE_RECOVERABLE, "True", wait_periods=10)
        assert k8s.get_resource_condition(ref, condition.CONDITION_TYPE_TERMINAL) is None

        apigateway_client.put_method(**resource_query, authorizationType='NONE')

        _assert_synced(ref)
        assert safe_get(partial(apigateway_client.get_integration, **resource_query)) is not None


@service_marker
@pytest.mark.canary
class TestIntegration:
    def test_create_update_integration(self, simple_integration, apigateway_client):
        (ref, cr, resource_query, _) = simple_integration
        get_integration = partial(apigateway_client.get_integration, **resource_query)

        assert safe_get(get_integration) is not None

        updates = {
            'requestTemplates': {
                'application/json': '{}',
            },
            'passthroughBehavior': 'WHEN_NO_TEMPLATES',
            'timeoutInMillis': 99,
        }
        k8s.patch_custom_resource(ref, {'spec': updates})
        time.sleep(MODIFY_WAIT_AFTER_SECONDS)

        aws_resource = get_integration()
        updated_fields = {field: aws_resource[field] for field in updates.keys()}
        assert updated_fields == updates
