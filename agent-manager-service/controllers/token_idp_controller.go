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
	"github.com/wso2/agent-manager/agent-manager-service/middleware"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/httpx"
	"github.com/wso2/agent-manager/agent-manager-service/pkg/logger"
	"github.com/wso2/agent-manager/agent-manager-service/services"
	"github.com/wso2/agent-manager/agent-manager-service/spec"
	"github.com/wso2/agent-manager/agent-manager-service/utils"
)

// TokenIdpController defines HTTP handlers for an organization's token IdPs.
type TokenIdpController interface {
	ListTokenIdps(w http.ResponseWriter, r *http.Request)
	CreateTokenIdp(w http.ResponseWriter, r *http.Request)
	GetTokenIdp(w http.ResponseWriter, r *http.Request)
	UpdateTokenIdp(w http.ResponseWriter, r *http.Request)
	DeleteTokenIdp(w http.ResponseWriter, r *http.Request)
	ListTokenIdpTypes(w http.ResponseWriter, r *http.Request)
	DiscoverTokenIdpEndpoints(w http.ResponseWriter, r *http.Request)
}

type tokenIdpController struct {
	svc services.TokenIdpService
}

// NewTokenIdpController creates a token IdP controller.
func NewTokenIdpController(svc services.TokenIdpService) TokenIdpController {
	return &tokenIdpController{svc: svc}
}

// ListTokenIdps handles GET /token-idps.
func (c *tokenIdpController) ListTokenIdps(w http.ResponseWriter, r *http.Request) {
	resp, err := c.svc.List(r.Context(), middleware.OUIDFromRequest(r))
	if err != nil {
		writeTokenIdpError(w, r, err, "Failed to list token IdPs")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// CreateTokenIdp handles POST /token-idps.
func (c *tokenIdpController) CreateTokenIdp(w http.ResponseWriter, r *http.Request) {
	doc, ok := decodeTokenIdpDocument(w, r, "")
	if !ok {
		return
	}
	resp, err := c.svc.Create(r.Context(), middleware.OUIDFromRequest(r), doc.Metadata.Name, &doc.Spec)
	if err != nil {
		writeTokenIdpError(w, r, err, "Failed to register the token IdP")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusCreated, resp)
}

// GetTokenIdp handles GET /token-idps/{tokenIdpName}.
func (c *tokenIdpController) GetTokenIdp(w http.ResponseWriter, r *http.Request) {
	resp, err := c.svc.Get(r.Context(), middleware.OUIDFromRequest(r), r.PathValue(utils.PathParamTokenIdpName))
	if err != nil {
		writeTokenIdpError(w, r, err, "Failed to get the token IdP")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// UpdateTokenIdp handles PUT /token-idps/{tokenIdpName}.
func (c *tokenIdpController) UpdateTokenIdp(w http.ResponseWriter, r *http.Request) {
	handle := r.PathValue(utils.PathParamTokenIdpName)
	doc, ok := decodeTokenIdpDocument(w, r, handle)
	if !ok {
		return
	}
	resp, err := c.svc.Update(r.Context(), middleware.OUIDFromRequest(r), handle, &doc.Spec)
	if err != nil {
		writeTokenIdpError(w, r, err, "Failed to update the token IdP")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// DeleteTokenIdp handles DELETE /token-idps/{tokenIdpName}.
func (c *tokenIdpController) DeleteTokenIdp(w http.ResponseWriter, r *http.Request) {
	if err := c.svc.Delete(r.Context(), middleware.OUIDFromRequest(r), r.PathValue(utils.PathParamTokenIdpName)); err != nil {
		writeTokenIdpError(w, r, err, "Failed to delete the token IdP")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListTokenIdpTypes handles GET /token-idps/types.
func (c *tokenIdpController) ListTokenIdpTypes(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteSuccessResponse(w, http.StatusOK, c.svc.Types())
}

// DiscoverTokenIdpEndpoints handles POST /token-idps/discovery.
func (c *tokenIdpController) DiscoverTokenIdpEndpoints(w http.ResponseWriter, r *http.Request) {
	var body spec.TokenIdpDiscoveryRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	resp, err := c.svc.Discover(r.Context(), body.Url)
	if err != nil {
		writeTokenIdpError(w, r, err, "Failed to read the discovery document")
		return
	}
	httpx.WriteSuccessResponse(w, http.StatusOK, resp)
}

// decodeTokenIdpDocument reads a posted TokenIdp document (see readDocument).
func decodeTokenIdpDocument(w http.ResponseWriter, r *http.Request, pathName string) (*spec.TokenIdpDocument, bool) {
	var doc spec.TokenIdpDocument
	ok := readDocument(w, r, &doc, func() (string, string, string) { return doc.ApiVersion, doc.Kind, doc.Metadata.Name },
		utils.KindTokenIdp, "token IdP", pathName)
	return &doc, ok
}

func writeTokenIdpError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	switch {
	case errors.Is(err, utils.ErrTokenIdpNotFound):
		httpx.WriteErrorResponse(w, http.StatusNotFound, "Token IdP not found")
	case errors.Is(err, utils.ErrOrganizationNotFound):
		httpx.WriteErrorResponse(w, http.StatusNotFound, "Organization not found")
	case errors.Is(err, utils.ErrTokenIdpHasOAuth2Keys):
		httpx.WriteErrorResponse(w, http.StatusConflict, "OAuth2 keys still use this token IdP. Delete them first.")
	case errors.Is(err, utils.ErrTokenIdpHandleTaken):
		httpx.WriteErrorResponse(w, http.StatusConflict, "A token IdP with that name already exists in this organization.")
	case errors.Is(err, utils.ErrTokenIdpImmutable):
		// The service's message says what is fixed and what to do instead.
		httpx.WriteErrorResponse(w, http.StatusConflict, err.Error())
	case errors.Is(err, httpx.ErrConflict):
		httpx.WriteErrorResponse(w, http.StatusConflict, "The token IdP changed while you were editing it. Reload it and try again.")
	case httpx.IsValidationError(err) != nil:
		logger.GetLogger(r.Context()).Warn(fallback, "error", err)
		httpx.WriteValidationErrorResponse(w, err)
	case errors.Is(err, audit.ErrRecorderUnavailable):
		logger.GetLogger(r.Context()).Error(fallback, "error", err)
		httpx.WriteErrorResponse(w, http.StatusServiceUnavailable, "Audit trail unavailable; the change was not applied")
	default:
		logger.GetLogger(r.Context()).Error(fallback, "error", err)
		httpx.WriteErrorResponse(w, http.StatusInternalServerError, fallback)
	}
}
