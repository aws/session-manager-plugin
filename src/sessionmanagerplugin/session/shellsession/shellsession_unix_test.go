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

//go:build darwin || freebsd || linux || netbsd || openbsd
// +build darwin freebsd linux netbsd openbsd

package shellsession

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// fakeStty puts an stty script on PATH that prints a saved state with a
// trailing newline for -g, and records the arguments of any other call.
func fakeStty(t *testing.T) (argsFile string) {
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	script := "#!/bin/sh\nif [ \"$1\" = \"-g\" ]; then\n  echo 500:5:bf:8a3b:3:1c\nelse\n  printf '%s' \"$1\" > " + argsFile + "\nfi\n"
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "stty"), []byte(script), 0755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

func TestGetStateTrimsTrailingNewline(t *testing.T) {
	fakeStty(t)
	var state bytes.Buffer
	assert.NoError(t, getState(&state))
	assert.Equal(t, "500:5:bf:8a3b:3:1c", state.String())
}

func TestSavedStateIsPassedBackToSttyWithoutNewline(t *testing.T) {
	argsFile := fakeStty(t)
	var state bytes.Buffer
	assert.NoError(t, getState(&state))
	assert.NoError(t, setState(&state))
	got, err := os.ReadFile(argsFile)
	assert.NoError(t, err)
	assert.Equal(t, "500:5:bf:8a3b:3:1c", string(got))
}
