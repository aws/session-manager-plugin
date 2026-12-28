// Copyright 2018 Amazon.com, Inc. or its affiliates. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License"). You may not
// use this file except in compliance with the License. A copy of the
// License is located at
//
// http://aws.amazon.com/apache2.0/
//
// or in the "license" file accompanying this file. This file is distributed
// on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND,
// either express or implied. See the License for the specific language governing
// permissions and limitations under the License.

// GOPATH builds otherwise use the pre-Go 1.24 key exchange defaults.
//go:debug tlsmlkem=1

// Package main represents the entry point of the ssm cli.
package main

import (
	"os"

	"github.com/aws/session-manager-plugin/src/ssmclicommands"
)

// Created a ssmcli binary, used for testing purpose only.
func main() {
	ssmclicommands.ValidateInput(os.Args, os.Stdout)
}
