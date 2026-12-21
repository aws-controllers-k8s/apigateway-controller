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
"""Bootstraps the resources required to run the API Gateway integration tests.
"""
import logging

from acktest.bootstrapping import Resources, BootstrapFailureException

from e2e import bootstrap_directory
from e2e.bootstrap_resources import BootstrapResources
from acktest.bootstrapping.elbv2 import NetworkLoadBalancer
from acktest.bootstrapping.cognito_identity import UserPool
from acktest.bootstrapping.firehose import DeliveryStream


def service_bootstrap() -> Resources:
    logging.getLogger().setLevel(logging.INFO)

    user_pool_1 = UserPool(name_prefix="ack-apigw-auth-pool-1")
    user_pool_2 = UserPool(name_prefix="ack-apigw-auth-pool-2")

    resources = BootstrapResources(
        NetworkLoadBalancer=NetworkLoadBalancer(
            name_prefix='vpc-link-test',
            scheme='internal',
            num_public_subnet=1,
            num_private_subnet=1,
        ),
        AuthorizerUserPool1=user_pool_1,
        AuthorizerUserPool2=user_pool_2,
        # API Gateway only writes access logs to streams named amazon-apigateway-*.
        AccessLogDeliveryStream=DeliveryStream(
            name_prefix='amazon-apigateway-ack-access-logs',
            s3_bucket_prefix='ack-apigw-access-logs',
        ),
    )

    try:
        resources.bootstrap()
    except BootstrapFailureException as ex:
        exit(254)

    return resources


if __name__ == "__main__":
    config = service_bootstrap()
    # Write config to current directory by default
    config.serialize(bootstrap_directory)
