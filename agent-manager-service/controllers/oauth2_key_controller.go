// Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package controllers

import (
	"errors"
	"net/http"

	"github.com/wso2/agent-manager/agent-manager-service/audit"
	"github.com/wso2/agent-manager/agent-manager-service/clients/keymanager"
	"github.com/wso2/agent-manager/agent-manager-service/middleware"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/logger"
	"github.com/wso2/agent-manager/agent-manager-service/services"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// OAuth2KeyController defines HTTP handlers for an organization's OAuth2 keys.
type OAuth2KeyController interface {
	ListOAuth2Keys(w http.ResponseWriter, r *http.Request)
	CreateOAuth2Key(w http.ResponseWriter, r *http.Request)
	GetOAuth2Key(w http.ResponseWriter, r *http.Request)
	DeleteOAuth2Key(w http.ResponseWriter, r *http.Request)
	GenerateOAuth2KeyToken(w http.ResponseWriter, r *http.Request)
}

type oauth2KeyController struct {
	svc services.OAuth2KeyService
}

// NewOAuth2KeyController creates an OAuth2 key controller.
func NewOAuth2KeyController(svc services.OAuth2KeyService) OAuth2KeyController {
	return &oauth2KeyController{svc: svc}
}

// ListOAuth2Keys handles GET /oauth2-keys.
func (c *oauth2KeyController) ListOAuth2Keys(w http.ResponseWriter, r *http.Request) {
	resp, err := c.svc.List(r.Context(), middleware.OUIDFromRequest(r))
	if err != nil {
		writeOAuth2KeyError(w, r, err, "Failed to list OAuth2 keys")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// CreateOAuth2Key handles POST /oauth2-keys.
func (c *oauth2KeyController) CreateOAuth2Key(w http.ResponseWriter, r *http.Request) {
	var doc spec.OAuth2KeyDocument
	if !readDocument(w, r, &doc, func() (string, string, string) { return doc.ApiVersion, doc.Kind, doc.Metadata.Name },
		utils.KindOAuth2Key, "OAuth2 key", "") {
		return
	}
	resp, err := c.svc.Create(r.Context(), middleware.OUIDFromRequest(r), doc.Metadata.Name, &doc.Spec)
	if err != nil {
		writeOAuth2KeyError(w, r, err, "Failed to create the OAuth2 key")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusCreated, resp)
}

// GetOAuth2Key handles GET /oauth2-keys/{keyName}.
func (c *oauth2KeyController) GetOAuth2Key(w http.ResponseWriter, r *http.Request) {
	resp, err := c.svc.Get(r.Context(), middleware.OUIDFromRequest(r), r.PathValue(utils.PathParamOAuth2KeyName))
	if err != nil {
		writeOAuth2KeyError(w, r, err, "Failed to get the OAuth2 key")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// DeleteOAuth2Key handles DELETE /oauth2-keys/{keyName}.
func (c *oauth2KeyController) DeleteOAuth2Key(w http.ResponseWriter, r *http.Request) {
	if err := c.svc.Delete(r.Context(), middleware.OUIDFromRequest(r), r.PathValue(utils.PathParamOAuth2KeyName)); err != nil {
		writeOAuth2KeyError(w, r, err, "Failed to delete the OAuth2 key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GenerateOAuth2KeyToken handles POST /oauth2-keys/{keyName}/token.
func (c *oauth2KeyController) GenerateOAuth2KeyToken(w http.ResponseWriter, r *http.Request) {
	var body spec.OAuth2KeyTokenRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	resp, err := c.svc.GenerateToken(r.Context(), middleware.OUIDFromRequest(r), r.PathValue(utils.PathParamOAuth2KeyName), &body)
	if err != nil {
		writeOAuth2KeyError(w, r, err, "Failed to generate an access token")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// oauth2KeyCallMessages say what each kind of token IdP failure means. The first group the caller
// caused or can act on; the second is the platform's configuration of the token IdP or its link to
// it, answered 502. Either way the token IdP's own explanation follows (see callErrorMessage), so the
// cause is on screen rather than only in the log.
var oauth2KeyCallMessages = map[string]struct {
	status  int
	message string
}{
	keymanager.ReasonRejected: {http.StatusBadRequest, "The token IdP rejected the client properties."},
	keymanager.ReasonTokenRequestRejected: {http.StatusBadRequest, "The token IdP refused these credentials. Check the client secret, and that the client " +
		"is allowed the client credentials grant and the scopes requested."},
	keymanager.ReasonClientNotFound: {http.StatusNotFound, "The client no longer exists at the token IdP. Delete this key, " +
		"and generate a new one if it is still needed."},
	keymanager.ReasonConflict:             {http.StatusConflict, "The token IdP reported a conflict with an existing client."},
	keymanager.ReasonUnsupportedOperation: {http.StatusConflict, "This token IdP does not support that operation."},
	keymanager.ReasonClientAuthMethodUnsupported: {http.StatusConflict, "This client authenticates with a private key, which the platform " +
		"cannot present on your behalf. Request its token from the token IdP directly."},

	keymanager.ReasonProvisioningCredentialRejected: {http.StatusBadGateway, "The token IdP refused the platform's credential. Check the " +
		"token IdP's provisioning credential, and that it is allowed to register applications."},
	keymanager.ReasonRateLimited:   {http.StatusBadGateway, "The token IdP is limiting requests. Try again shortly."},
	keymanager.ReasonUnreachable:   {http.StatusBadGateway, "The platform could not reach the token IdP."},
	keymanager.ReasonUpstreamError: {http.StatusBadGateway, "The token IdP returned an error."},
}

// callErrorMessage is the message for a token IdP failure, followed by its cause when there is one.
func callErrorMessage(message string, callErr *keymanager.CallError) string {
	switch {
	case callErr.Message == "":
		return message
	case callErr.UpstreamStatus != 0:
		return message + " The token IdP answered: " + callErr.Message
	default:
		return message + " Cause: " + callErr.Message
	}
}

func writeOAuth2KeyError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var callErr *keymanager.CallError
	switch {
	case errors.As(err, &callErr):
		logger.GetLogger(r.Context()).Error(fallback, "reason", callErr.Reason, "upstreamStatus", callErr.UpstreamStatus, "detail", callErr.Detail)
		m, ok := oauth2KeyCallMessages[callErr.Reason]
		if !ok {
			m.status, m.message = http.StatusBadGateway, fallback+"."
		}
		httpx.WriteErrorResponse(w, m.status, callErrorMessage(m.message, callErr))
	case errors.Is(err, utils.ErrOAuth2KeyNotFound):
		httpx.WriteErrorResponse(w, http.StatusNotFound, "OAuth2 key not found")
	case errors.Is(err, utils.ErrOAuth2KeyHandleTaken):
		httpx.WriteErrorResponse(w, http.StatusConflict, "An OAuth2 key with that name already exists in this organization.")
	case errors.Is(err, utils.ErrOAuth2KeyClientTaken):
		httpx.WriteErrorResponse(w, http.StatusConflict, "That client is already recorded for this token IdP.")
	case errors.Is(err, utils.ErrTokenIdpDisabled):
		httpx.WriteErrorResponse(w, http.StatusConflict, "This token IdP is disabled. Its keys can still be viewed and "+
			"deleted, but no keys or tokens can be issued through it until it is enabled again.")
	case errors.Is(err, utils.ErrOAuth2KeyCannotGetToken):
		// The service's message says why the key cannot get a token.
		httpx.WriteErrorResponse(w, http.StatusConflict, err.Error())
	case errors.Is(err, utils.ErrTokenIdpNotFound), errors.Is(err, utils.ErrOrganizationNotFound),
		httpx.IsValidationError(err) != nil, errors.Is(err, audit.ErrRecorderUnavailable):
		writeTokenIdpError(w, r, err, fallback)
	default:
		logger.GetLogger(r.Context()).Error(fallback, "error", err)
		httpx.WriteErrorResponse(w, http.StatusInternalServerError, fallback)
	}
}
