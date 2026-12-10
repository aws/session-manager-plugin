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
	"bytes"
	"fmt"
	"testing"

	wsChannelMock "github.com/aws/session-manager-plugin/src/communicator/mocks"
	dataChannelMock "github.com/aws/session-manager-plugin/src/datachannel/mocks"
	"github.com/aws/session-manager-plugin/src/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func portProperties(values map[string]interface{}) interface{} {
	properties := map[string]interface{}{}
	for name, value := range values {
		properties[name] = value
	}
	return properties
}

func TestParseRequestedSession(t *testing.T) {
	request := parseRequestedSession(`{"Target": "i-0123abc", "DocumentName": " AWS-StartPortForwardingSession ",` +
		` "Parameters": {"portNumber": ["80"], "localPortNumber": ["8080"], "localUnixSocket": "/tmp/s.sock"}}`)
	assert.True(t, request.Known)
	assert.Equal(t, "AWS-StartPortForwardingSession", request.DocumentName)
	port, ok := request.parameter(localPortNumberParameter)
	assert.True(t, ok)
	assert.Equal(t, "8080", port)
	socket, ok := request.parameter(localUnixSocketParameter)
	assert.True(t, ok)
	assert.Equal(t, "/tmp/s.sock", socket)
	_, ok = request.parameter(localConnectionTypeParameter)
	assert.False(t, ok)

	shell := parseRequestedSession(`{"Target": "ecs:cluster_task_runtime"}`)
	assert.True(t, shell.Known)
	assert.Equal(t, "", shell.DocumentName)

	assert.False(t, parseRequestedSession(`not json`).Known)
	assert.False(t, parseRequestedSession(`{"DocumentName": "SSM-SessionManagerRunShell"}`).Known)
}

func TestValidateNodeSession(t *testing.T) {
	listenOnPort := func(port string) interface{} {
		return portProperties(map[string]interface{}{"type": "LocalPortForwarding", "portNumber": "80", "localPortNumber": port})
	}
	listenOnSocket := func(path string) interface{} {
		return portProperties(map[string]interface{}{"type": "LocalPortForwarding", "portNumber": "80",
			"localConnectionType": "unix", "localUnixSocket": path})
	}
	stdio := portProperties(map[string]interface{}{"portNumber": "22"})

	tests := []struct {
		name        string
		request     string
		sessionType string
		properties  interface{}
		wantErr     string
	}{
		{"default shell", `{"Target": "i-1"}`, "Standard_Stream", nil, ""},
		{"ecs execute-command", `{"Target": "ecs:c_t_r"}`, "Standard_Stream", nil, ""},
		{"port forwarding with requested port", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSession",` +
			` "Parameters": {"portNumber": ["80"], "localPortNumber": ["15432"]}}`, "Port", listenOnPort("15432"), ""},
		{"port forwarding without local port", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSession",` +
			` "Parameters": {"portNumber": ["80"]}}`, "Port", listenOnPort("0"), ""},
		{"port forwarding without local port answered with empty port", `{"Target": "i-1",` +
			` "DocumentName": "AWS-StartPortForwardingSession", "Parameters": {"portNumber": ["80"]}}`, "Port",
			listenOnPort(""), ""},
		{"port forwarding with requested port 0 answered with empty port", `{"Target": "i-1",` +
			` "DocumentName": "AWS-StartPortForwardingSession", "Parameters": {"portNumber": ["80"], "localPortNumber": ["0"]}}`,
			"Port", listenOnPort(""), ""},
		{"port forwarding by document ARN", `{"Target": "i-1",` +
			` "DocumentName": "arn:aws:ssm:us-east-1::document/AWS-StartPortForwardingSessionToRemoteHost",` +
			` "Parameters": {"host": ["db.example.com"], "localPortNumber": ["15432"]}}`, "Port", listenOnPort("15432"), ""},
		{"port forwarding to socket", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSessionToSocket",` +
			` "Parameters": {"portNumber": ["80"], "localUnixSocket": [" /tmp/db.sock "]}}`, "Port",
			listenOnSocket("/tmp/db.sock "), ""},
		{"ssh over session manager", `{"Target": "i-1", "DocumentName": "AWS-StartSSHSession",` +
			` "Parameters": {"portNumber": ["22"]}}`, "Port", stdio, ""},
		{"other teams' documents keep today's behavior", `{"Target": "i-1",` +
			` "DocumentName": "AWSFleetManager-StartGUIConnection", "Parameters": {"localPortNumber": ["9000"]}}`,
			"Port", listenOnPort("9001"), ""},
		{"ecs document name keeps today's behavior", `{"Target": "ecs:c_t_r",` +
			` "DocumentName": "AmazonECS-ExecuteInteractiveCommand"}`, "Port", listenOnPort("8080"), ""},
		{"no document name answered with port", `{"Target": "i-1"}`, "Port", listenOnPort("8080"), ""},
		{"no document name answered with socket", `{"Target": "i-1"}`, "Port", listenOnSocket("/tmp/db.sock"), ""},
		{"ecs execute-command answered with port", `{"Target": "ecs:c_t_r"}`, "Port", listenOnPort("8080"), ""},
		{"request not readable", `not json`, "Port", listenOnPort("8080"), ""},

		{"custom document with default local port", `{"Target": "i-1", "DocumentName": "MyDbTunnel"}`,
			"Port", listenOnPort("9999"), ""},
		{"custom document with hard-coded local port", `{"Target": "i-1", "DocumentName": "MyDbTunnel",` +
			` "Parameters": {"localPortNumber": ["15432"]}}`, "Port", listenOnPort("8080"), ""},
		{"custom document with default socket", `{"Target": "i-1", "DocumentName": "MySocketTunnel",` +
			` "Parameters": {"localPortNumber": ["15432"]}}`, "Port", listenOnSocket("/tmp/db.sock"), ""},
		{"custom document with default port and requested socket", `{"Target": "i-1", "DocumentName": "MyDbTunnel",` +
			` "Parameters": {"localUnixSocket": ["/tmp/db.sock"]}}`, "Port", listenOnPort("9999"), ""},

		{"shell answered with port", `{"Target": "i-0123456789abcdef0", "DocumentName": "SSM-SessionManagerRunShell"}`,
			"Port", listenOnPort("8080"), "document SSM-SessionManagerRunShell doesn't start port sessions"},
		{"shell answered with database port", `{"Target": "i-0123456789abcdef0", "DocumentName": "SSM-SessionManagerRunShell"}`,
			"Port", listenOnPort("5432"), "doesn't start port sessions"},
		{"shell answered with socket", `{"Target": "i-0123456789abcdef0", "DocumentName": "SSM-SessionManagerRunShell"}`,
			"Port", listenOnSocket("/root/.agent.sock"), "doesn't start port sessions"},
		{"interactive command answered with port", `{"Target": "i-1", "DocumentName": "AWS-StartInteractiveCommand",` +
			` "Parameters": {"command": ["top"]}}`, "Port", stdio, "doesn't start port sessions"},
		{"password reset answered with port", `{"Target": "i-1", "DocumentName": "AWS-PasswordReset",` +
			` "Parameters": {"username": ["ec2-user"]}}`, "Port", listenOnPort("8080"), "doesn't start port sessions"},
		{"ssh answered with listener", `{"Target": "i-1", "DocumentName": "AWS-StartSSHSession",` +
			` "Parameters": {"portNumber": ["22"]}}`, "Port", listenOnPort("2222"), "doesn't open one"},
		{"different local port", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSession",` +
			` "Parameters": {"portNumber": ["6379"], "localPortNumber": ["15432"]}}`, "Port", listenOnPort("6379"),
			`local port "6379"`},
		{"node picks local port when none requested", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSession",` +
			` "Parameters": {"portNumber": ["5432"]}}`, "Port", listenOnPort("5432"),
			`local port "5432", but localPortNumber is "0"`},
		{"node picks local port when none requested to remote host", `{"Target": "i-1",` +
			` "DocumentName": "AWS-StartPortForwardingSessionToRemoteHost", "Parameters": {"host": ["db.example.com"]}}`,
			"Port", listenOnPort("5432"), `local port "5432", but localPortNumber is "0"`},
		{"socket instead of port", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSession",` +
			` "Parameters": {"portNumber": ["80"]}}`, "Port", listenOnSocket("/tmp/x.sock"),
			"requested a Unix socket listener"},
		{"different socket", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSessionToSocket",` +
			` "Parameters": {"localUnixSocket": ["/tmp/db.sock"]}}`, "Port", listenOnSocket("/tmp/other.sock"),
			`Unix socket "/tmp/other.sock"`},
		{"port instead of socket", `{"Target": "i-1", "DocumentName": "AWS-StartPortForwardingSessionToSocket",` +
			` "Parameters": {"localUnixSocket": ["/tmp/db.sock"]}}`, "Port", listenOnPort("8080"),
			"requested a TCP listener"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateNodeSession(parseRequestedSession(test.request), test.sessionType, test.properties)
			if test.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), test.wantErr)
			}
		})
	}
}

func TestExecuteRejectsUnrequestedPortSession(t *testing.T) {
	wsChannel := &wsChannelMock.IWebSocketChannel{}
	wsChannel.On("SetOnMessage", mock.Anything)
	wsChannel.On("SetOnError", mock.Anything)
	dataChannel := &dataChannelMock.IDataChannel{}
	dataChannel.On("Initialize", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()
	dataChannel.On("SetWebsocket", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return()
	dataChannel.On("GetWsChannel").Return(wsChannel)
	dataChannel.On("RegisterOutputStreamHandler", mock.Anything, mock.Anything)
	dataChannel.On("ResendStreamDataMessageScheduler", mock.Anything).Return(nil)
	dataChannel.On("Open", mock.Anything).Return(nil)
	isSessionTypeSet := make(chan bool, 1)
	isSessionTypeSet <- true
	dataChannel.On("IsSessionTypeSet").Return(isSessionTypeSet)
	dataChannel.On("IsStreamMessageResendTimeout").Return(make(chan bool, 1))
	dataChannel.On("GetSessionType").Return("Port")
	dataChannel.On("GetSessionProperties").Return(
		map[string]interface{}{"type": "LocalPortForwarding", "portNumber": "80", "localPortNumber": "8080"})

	session := &Session{SessionId: "user-012345", DataChannel: dataChannel,
		requestedSession: parseRequestedSession(`{"Target": "i-0123abc", "DocumentName": "SSM-SessionManagerRunShell"}`)}

	origTerminate, origHandlers := terminateRejectedSession, setSessionHandlersWithSessionType
	defer func() {
		terminateRejectedSession, setSessionHandlersWithSessionType = origTerminate, origHandlers
	}()
	terminated := false
	terminateRejectedSession = func(session *Session, log log.T) error {
		terminated = true
		return nil
	}
	handlersStarted := false
	setSessionHandlersWithSessionType = func(session *Session, log log.T) error {
		handlersStarted = true
		return nil
	}

	err := session.Execute(logger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "session rejected")
	assert.True(t, terminated)
	assert.False(t, handlersStarted)
}

func TestValidateInputAndStartSessionKeepsRequest(t *testing.T) {
	var buffer bytes.Buffer
	sessionResponse := "{\"SessionId\": \"user-012345\", \"TokenValue\": \"ABCD\", \"StreamUrl\": \"wss://ssmmessages.us-east-1.amazonaws.com/v1/data-channel/user-012345?role=publish_subscribe\"}"
	args := []string{"session-manager-plugin", sessionResponse, "us-east-1", "StartSession", "",
		`{"Target": "i-0123abc", "DocumentName": "AWS-StartPortForwardingSession", "Parameters": {"localPortNumber": ["15432"]}}`,
		"https://ssm.us-east-1.amazonaws.com"}

	origStart := startSession
	defer func() { startSession = origStart }()
	var got requestedSession
	startSession = func(session *Session, log log.T) error {
		got = session.requestedSession
		return fmt.Errorf("stop")
	}

	ValidateInputAndStartSession(args, &buffer)
	assert.True(t, got.Known)
	assert.Equal(t, "AWS-StartPortForwardingSession", got.DocumentName)
	port, _ := got.parameter(localPortNumberParameter)
	assert.Equal(t, "15432", port)
}
