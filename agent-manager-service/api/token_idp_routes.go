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

package api

import (
	"github.com/wso2/agent-manager/agent-manager-service/controllers"
	"github.com/wso2/agent-manager/agent-manager-service/middleware"
	"github.com/wso2/agent-manager/agent-manager-service/rbac"
)

// registerTokenIdpRoutes registers an organization's token IdP routes. The static types and discovery
// routes take precedence over {tokenIdpName}, which is why those two handles are reserved.
func registerTokenIdpRoutes(rr *middleware.RouteRegistrar, ctrl controllers.TokenIdpController) {
	const base = "/token-idps"
	rr.HandleFuncWithValidationAndAuthz("GET "+base, rbac.TokenIdpRead, ctrl.ListTokenIdps)
	rr.HandleFuncWithValidationAndAuthz("POST "+base, rbac.TokenIdpCreate, ctrl.CreateTokenIdp)
	rr.HandleFuncWithValidationAndAuthz("GET "+base+"/types", rbac.TokenIdpRead, ctrl.ListTokenIdpTypes)
	// Discovery fills the form for either a new or an existing token IdP, so either grant may use it.
	rr.HandleFuncWithValidationAndAnyAuthz("POST "+base+"/discovery", ctrl.DiscoverTokenIdpEndpoints,
		rbac.TokenIdpCreate, rbac.TokenIdpUpdate)
	rr.HandleFuncWithValidationAndAuthz("GET "+base+"/{tokenIdpName}", rbac.TokenIdpRead, ctrl.GetTokenIdp)
	rr.HandleFuncWithValidationAndAuthz("PUT "+base+"/{tokenIdpName}", rbac.TokenIdpUpdate, ctrl.UpdateTokenIdp)
	rr.HandleFuncWithValidationAndAuthz("DELETE "+base+"/{tokenIdpName}", rbac.TokenIdpDelete, ctrl.DeleteTokenIdp)
}
