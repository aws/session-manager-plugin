// Copyright 2026 Amazon.com, Inc. or its affiliates. All Rights Reserved.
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

package session

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/session-manager-plugin/src/config"
	"github.com/aws/session-manager-plugin/src/jsonutil"
)

const (
	sshSessionDocument      = "AWS-StartSSHSession"
	localPortForwardingType = "LocalPortForwarding"
	unixConnectionType      = "unix"

	defaultLocalPortNumber       = "0"
	localPortNumberParameter     = "localPortNumber"
	localUnixSocketParameter     = "localUnixSocket"
	localConnectionTypeParameter = "localConnectionType"
)

// Session Manager documents that never start a Port session.
var nonPortSessionDocuments = map[string]bool{
	"SSM-SessionManagerRunShell":     true,
	"AWS-PasswordReset":              true,
	"AWS-StartInteractiveCommand":    true,
	"AWS-StartNonInteractiveCommand": true,
}

// Session Manager port forwarding documents, and whether each listens on a Unix socket.
var awsPortForwardingDocuments = map[string]bool{
	"AWS-StartPortForwardingSession":             false,
	"AWS-StartPortForwardingSessionToRemoteHost": false,
	"AWS-StartPortForwardingSessionToSocket":     true,
}

type startSessionRequest struct {
	Target       string                     `json:"Target"`
	DocumentName string                     `json:"DocumentName"`
	Parameters   map[string]json.RawMessage `json:"Parameters"`
}

type requestedSession struct {
	Known        bool
	DocumentName string
	Parameters   map[string][]string
}

type nodePortProperties struct {
	Type                string `json:"type"`
	LocalPortNumber     string `json:"localPortNumber"`
	LocalUnixSocket     string `json:"localUnixSocket"`
	LocalConnectionType string `json:"localConnectionType"`
}

func parseRequestedSession(rawRequest string) requestedSession {
	var request startSessionRequest
	if err := json.Unmarshal([]byte(rawRequest), &request); err != nil || request.Target == "" {
		return requestedSession{}
	}
	parameters := make(map[string][]string, len(request.Parameters))
	for name, raw := range request.Parameters {
		var values []string
		if err := json.Unmarshal(raw, &values); err != nil {
			var value string
			if err := json.Unmarshal(raw, &value); err != nil {
				continue
			}
			values = []string{value}
		}
		parameters[name] = values
	}
	return requestedSession{
		Known:        true,
		DocumentName: documentNameFromRequest(request.DocumentName),
		Parameters:   parameters,
	}
}

func documentNameFromRequest(documentName string) string {
	documentName = strings.TrimSpace(documentName)
	if strings.HasPrefix(documentName, "arn:") {
		if index := strings.Index(documentName, ":document/"); index >= 0 {
			return documentName[index+len(":document/"):]
		}
	}
	return documentName
}

func (r requestedSession) parameter(name string) (string, bool) {
	values, ok := r.Parameters[name]
	if !ok || len(values) == 0 {
		return "", false
	}
	return strings.TrimSpace(values[0]), true
}

// validateNodeSession rejects session types and local listeners that a genuine agent never reports for the
// request. Requests without a document name, other documents and unreadable requests aren't checked.
func validateNodeSession(request requestedSession, sessionType string, sessionProperties interface{}) error {
	if !request.Known || sessionType != config.PortPluginName {
		return nil
	}

	documentName := request.DocumentName
	if nonPortSessionDocuments[documentName] {
		return fmt.Errorf("the managed node requested a %s session, but document %s doesn't start port sessions",
			config.PortPluginName, documentName)
	}

	var properties nodePortProperties
	if err := jsonutil.Remarshal(sessionProperties, &properties); err != nil {
		return fmt.Errorf("the managed node sent session properties that can't be read: %v", err)
	}
	if properties.Type != localPortForwardingType {
		return nil
	}

	if documentName == sshSessionDocument {
		return fmt.Errorf("the managed node requested a local listener, but document %s doesn't open one",
			sshSessionDocument)
	}
	expectUnix, isAwsPortDocument := awsPortForwardingDocuments[documentName]
	if !isAwsPortDocument {
		return nil
	}

	requestedPort, _ := request.parameter(localPortNumberParameter)
	requestedSocket, hasSocket := request.parameter(localUnixSocketParameter)
	if requestedConnectionType, ok := request.parameter(localConnectionTypeParameter); ok {
		expectUnix = requestedConnectionType == unixConnectionType
	}

	if listensOnUnix := properties.LocalConnectionType == unixConnectionType; listensOnUnix != expectUnix {
		return fmt.Errorf("the managed node requested a %s listener, but document %s opens a %s listener",
			listenerKind(listensOnUnix), documentName, listenerKind(expectUnix))
	}
	if expectUnix {
		if hasSocket && strings.TrimSpace(properties.LocalUnixSocket) != requestedSocket {
			return fmt.Errorf("the managed node requested Unix socket %q, but %s is %q",
				properties.LocalUnixSocket, localUnixSocketParameter, requestedSocket)
		}
		return nil
	}
	// When the request doesn't set localPortNumber, the documents use their default "0", so a genuine agent
	// reports "0" or nothing and the plugin listens on a random free port.
	if localPortOrDefault(properties.LocalPortNumber) != localPortOrDefault(requestedPort) {
		return fmt.Errorf("the managed node requested local port %q, but %s is %q",
			properties.LocalPortNumber, localPortNumberParameter, localPortOrDefault(requestedPort))
	}
	return nil
}

// localPortOrDefault returns the port, or "0" (a random free port, the documents' default) when it's empty.
func localPortOrDefault(port string) string {
	if port = strings.TrimSpace(port); port == "" {
		return defaultLocalPortNumber
	}
	return port
}

func listenerKind(unix bool) string {
	if unix {
		return "Unix socket"
	}
	return "TCP"
}
