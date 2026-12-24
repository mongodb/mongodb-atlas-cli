// Copyright 2024 MongoDB Inc
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

type GroupedAndSortedCommands []Group

type Group struct {
	Name        string
	Description string
	Commands    []Command
}

type Command struct {
	// Name overrides the command name derived from the operation ID. It is set
	// for curated commands driven by the hierarchy file (e.g. "create",
	// "restart-primaries"); the operation ID becomes an alias.
	Name string
	// GroupID groups the command in the help output of its parent
	// ("crud", "actions", "components"). Empty means the default section.
	GroupID           string
	OperationID       string
	ShortOperationID  string
	Aliases           []string
	Description       string
	Unauthenticated   bool
	RequestParameters RequestParameters
	Versions          []CommandVersion
	Watcher           *WatcherProperties
}

type RequestParameters struct {
	URL             string
	QueryParameters []Parameter
	URLParameters   []Parameter
	// BodyParameters contains the request body fields flattened into flags.
	// It is empty when the body is not simple (contains an array of objects,
	// a oneOf/anyOf, a free-form map, ...) or when versions disagree; commands
	// without body parameters fall back to --file/stdin input.
	BodyParameters []Parameter
	Verb           string
}

type CommandVersion struct {
	Version              Version
	Sunset               *time.Time
	PublicPreview        bool
	Deprecated           bool
	RequestContentType   string
	ResponseContentTypes []string
}

type Parameter struct {
	Name        string
	Aliases     []string
	Short       string
	Description string
	Required    bool
	Type        ParameterType
	// Property is the dot-separated JSON path of the field inside the request
	// body (e.g. "serviceAccount.description"). It is only set for body
	// parameters; URL and query parameters leave it empty.
	Property string
}

type ParameterType struct {
	IsArray bool
	Type    ParameterConcreteType
}

type ParameterConcreteType string

const (
	TypeString ParameterConcreteType = "string"
	TypeInt    ParameterConcreteType = "int"
	TypeBool   ParameterConcreteType = "bool"
	TypeFloat  ParameterConcreteType = "float"
)

type HTTPVerb string

func ToHTTPVerb(s string) (string, error) {
	verb := strings.ToUpper(s)

	switch verb {
	case http.MethodDelete:
		return "http.MethodDelete", nil
	case http.MethodGet:
		return "http.MethodGet", nil
	case http.MethodPatch:
		return "http.MethodPatch", nil
	case http.MethodPost:
		return "http.MethodPost", nil
	case http.MethodPut:
		return "http.MethodPut", nil
	default:
		return "", fmt.Errorf("invalid HTTP verb: %s", s)
	}
}

type WatcherProperties struct {
	Get    WatcherGetProperties
	Expect *WatcherExpectProperties
}

type WatcherGetProperties struct {
	OperationID string
	Version     Version
	Params      map[string]string
}

type WatcherExpectProperties struct {
	HTTPCode int
	Match    *WatcherMatchProperties
}

type WatcherMatchProperties struct {
	Path   string
	Values []string
}

// NewSunset creates a pointer to a time.Time representing a sunset date.
// It takes year, month, and day parameters and returns a *time.Time set to UTC midnight.
func NewSunset(year int, month int, day int) *time.Time {
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	return &t
}
