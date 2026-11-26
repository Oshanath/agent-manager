/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { useFeatureManagement } from "../FeatureManagementProvider";

export interface CredentialsFeatures {
  /** The OAuth2 keys tab: list, view, and generate tokens. */
  canViewOAuth2Keys: boolean;
  /** Generating a key also needs the token IdPs to choose from. */
  canCreateOAuth2Keys: boolean;
  canDeleteOAuth2Keys: boolean;
}

/** The org Credentials page's OAuth2 keys. Module tabs follow their own access. */
export function useCredentialsFeatures(): CredentialsFeatures {
  const { hasAccess } = useFeatureManagement();
  const canViewOAuth2Keys = hasAccess("oauth2_key_read");
  return {
    canViewOAuth2Keys,
    canCreateOAuth2Keys:
      canViewOAuth2Keys && hasAccess("oauth2_key_create") && hasAccess("token_idp_read"),
    canDeleteOAuth2Keys: canViewOAuth2Keys && hasAccess("oauth2_key_delete"),
  };
}
