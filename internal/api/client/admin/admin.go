// GoToSocial
// Copyright (C) GoToSocial Authors admin@gotosocial.org
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package admin

import (
	"net/http"
	"time"

	apiutil "code.superseriousbusiness.org/gotosocial/internal/api/util"
	"code.superseriousbusiness.org/gotosocial/internal/processing"
	"code.superseriousbusiness.org/gotosocial/internal/state"
	"codeberg.org/gruf/go-cache/v3"
	"github.com/gin-gonic/gin"
)

const (
	BasePath                                   = "/v1/admin"
	WithID                                     = "/:" + apiutil.IDKey
	EmojiPath                                  = BasePath + "/custom_emojis"
	EmojiPathWithID                            = EmojiPath + WithID
	EmojiCategoriesPath                        = EmojiPath + "/categories"
	DomainBlocksPath                           = BasePath + "/domain_blocks"
	DomainBlocksPathWithID                     = DomainBlocksPath + WithID
	DomainAllowsPath                           = BasePath + "/domain_allows"
	DomainAllowsPathWithID                     = DomainAllowsPath + WithID
	DomainLimitsPath                           = BasePath + "/domain_limits"
	DomainLimitsPathWithID                     = DomainLimitsPath + WithID
	DomainPermissionDraftsPath                 = BasePath + "/domain_permission_drafts"
	DomainPermissionDraftsPathWithID           = DomainPermissionDraftsPath + WithID
	DomainPermissionDraftAcceptPath            = DomainPermissionDraftsPathWithID + "/accept"
	DomainPermissionDraftRemovePath            = DomainPermissionDraftsPathWithID + "/remove"
	DomainPermissionExcludesPath               = BasePath + "/domain_permission_excludes"
	DomainPermissionExcludesPathWithID         = DomainPermissionExcludesPath + WithID
	DomainPermissionSubscriptionsPath          = BasePath + "/domain_permission_subscriptions"
	DomainPermissionSubscriptionsPathWithID    = DomainPermissionSubscriptionsPath + WithID
	DomainPermissionSubscriptionsPreviewPath   = DomainPermissionSubscriptionsPath + "/preview"
	DomainPermissionSubscriptionRemovePath     = DomainPermissionSubscriptionsPathWithID + "/remove"
	DomainPermissionSubscriptionTestPath       = DomainPermissionSubscriptionsPathWithID + "/test"
	DomainKeysExpirePath                       = BasePath + "/domain_keys_expire"
	HeaderAllowsPath                           = BasePath + "/header_allows"
	HeaderAllowsPathWithID                     = HeaderAllowsPath + WithID
	HeaderBlocksPath                           = BasePath + "/header_blocks"
	HeaderBlocksPathWithID                     = HeaderBlocksPath + WithID
	AccountsV1Path                             = BasePath + "/accounts"
	AccountsV2Path                             = "/v2/admin/accounts"
	AccountsPathWithID                         = AccountsV1Path + WithID
	AccountsActionPath                         = AccountsPathWithID + "/action"
	AccountsApprovePath                        = AccountsPathWithID + "/approve"
	AccountsRejectPath                         = AccountsPathWithID + "/reject"
	MediaCleanupPath                           = BasePath + "/media_cleanup"
	MediaPurgePath                             = BasePath + "/media_purge"
	MediaRefetchPath                           = BasePath + "/media_refetch"
	ReportsPath                                = BasePath + "/reports"
	ReportsPathWithID                          = ReportsPath + WithID
	ReportsResolvePath                         = ReportsPathWithID + "/resolve"
	EmailPath                                  = BasePath + "/email"
	EmailTestPath                              = EmailPath + "/test"
	InstanceRulesPath                          = BasePath + "/instance/rules"
	InstanceRulesPathWithID                    = InstanceRulesPath + WithID
	InstancesPath                              = BasePath + "/instances"
	InstancesPathWithID                        = InstancesPath + WithID
	InstanceClearDeliveryErrorsPath            = InstancesPathWithID + "/clear_delivery_errors"
	QuoteRequestRetryPath                      = BasePath + "/quote_requests" + WithID + "/retry"
	RelaySubscriptionsPath                     = BasePath + "/relay_subscriptions"
	RelaySubscriptionsPathWithID               = RelaySubscriptionsPath + WithID
	RelaySubscriptionMatchersPath              = RelaySubscriptionsPathWithID + "/matchers"
	RelaySubscriptionMatchersPathWithMatcherID = RelaySubscriptionMatchersPath + "/:" + apiutil.RelayMatcherIDKey

	FilterQueryKey        = "filter"
	MaxShortcodeDomainKey = "max_shortcode_domain"
	MinShortcodeDomainKey = "min_shortcode_domain"
	DomainQueryKey        = "domain"
)

type Module struct {
	processor    *processing.Processor
	state        *state.State
	quoteRetries cache.Cache[string, time.Time]
}

func New(state *state.State, processor *processing.Processor) *Module {
	return &Module{
		processor:    processor,
		state:        state,
		quoteRetries: cache.New[string, time.Time](0, 256),
	}
}

func (m *Module) Route(attachHandler func(method string, path string, f ...gin.HandlerFunc) gin.IRoutes) {
	// emoji stuff
	attachHandler(http.MethodPost, EmojiPath, m.EmojiCreatePOSTHandler)
	attachHandler(http.MethodGet, EmojiPath, m.EmojisGETHandler)
	attachHandler(http.MethodDelete, EmojiPathWithID, m.EmojiDELETEHandler)
	attachHandler(http.MethodGet, EmojiPathWithID, m.EmojiGETHandler)
	attachHandler(http.MethodPatch, EmojiPathWithID, m.EmojiPATCHHandler)
	attachHandler(http.MethodGet, EmojiCategoriesPath, m.EmojiCategoriesGETHandler)

	// domain block stuff
	attachHandler(http.MethodPost, DomainBlocksPath, m.DomainBlocksPOSTHandler)
	attachHandler(http.MethodGet, DomainBlocksPath, m.DomainBlocksGETHandler)
	attachHandler(http.MethodGet, DomainBlocksPathWithID, m.DomainBlockGETHandler)
	attachHandler(http.MethodPut, DomainBlocksPathWithID, m.DomainBlockUpdatePUTHandler)
	attachHandler(http.MethodDelete, DomainBlocksPathWithID, m.DomainBlockDELETEHandler)

	// domain allow stuff
	attachHandler(http.MethodPost, DomainAllowsPath, m.DomainAllowsPOSTHandler)
	attachHandler(http.MethodGet, DomainAllowsPath, m.DomainAllowsGETHandler)
	attachHandler(http.MethodGet, DomainAllowsPathWithID, m.DomainAllowGETHandler)
	attachHandler(http.MethodPut, DomainAllowsPathWithID, m.DomainAllowUpdatePUTHandler)
	attachHandler(http.MethodDelete, DomainAllowsPathWithID, m.DomainAllowDELETEHandler)

	// domain limits stuff
	attachHandler(http.MethodGet, DomainLimitsPath, m.DomainLimitsGETHandler)
	attachHandler(http.MethodPost, DomainLimitsPath, m.DomainLimitsPOSTHandler)
	attachHandler(http.MethodPut, DomainLimitsPathWithID, m.DomainLimitPUTHandler)
	attachHandler(http.MethodDelete, DomainLimitsPathWithID, m.DomainLimitDELETEHandler)

	// domain permission draft stuff
	attachHandler(http.MethodPost, DomainPermissionDraftsPath, m.DomainPermissionDraftsPOSTHandler)
	attachHandler(http.MethodGet, DomainPermissionDraftsPath, m.DomainPermissionDraftsGETHandler)
	attachHandler(http.MethodGet, DomainPermissionDraftsPathWithID, m.DomainPermissionDraftGETHandler)
	attachHandler(http.MethodPost, DomainPermissionDraftAcceptPath, m.DomainPermissionDraftAcceptPOSTHandler)
	attachHandler(http.MethodPost, DomainPermissionDraftRemovePath, m.DomainPermissionDraftRemovePOSTHandler)

	// domain permission excludes stuff
	attachHandler(http.MethodPost, DomainPermissionExcludesPath, m.DomainPermissionExcludesPOSTHandler)
	attachHandler(http.MethodGet, DomainPermissionExcludesPath, m.DomainPermissionExcludesGETHandler)
	attachHandler(http.MethodGet, DomainPermissionExcludesPathWithID, m.DomainPermissionExcludeGETHandler)
	attachHandler(http.MethodDelete, DomainPermissionExcludesPathWithID, m.DomainPermissionExcludeDELETEHandler)

	// domain permission subscriptions stuff
	attachHandler(http.MethodPost, DomainPermissionSubscriptionsPath, m.DomainPermissionSubscriptionPOSTHandler)
	attachHandler(http.MethodGet, DomainPermissionSubscriptionsPath, m.DomainPermissionSubscriptionsGETHandler)
	attachHandler(http.MethodGet, DomainPermissionSubscriptionsPreviewPath, m.DomainPermissionSubscriptionsPreviewGETHandler)
	attachHandler(http.MethodGet, DomainPermissionSubscriptionsPathWithID, m.DomainPermissionSubscriptionGETHandler)
	attachHandler(http.MethodPatch, DomainPermissionSubscriptionsPathWithID, m.DomainPermissionSubscriptionPATCHHandler)
	attachHandler(http.MethodPost, DomainPermissionSubscriptionRemovePath, m.DomainPermissionSubscriptionRemovePOSTHandler)
	attachHandler(http.MethodPost, DomainPermissionSubscriptionTestPath, m.DomainPermissionSubscriptionTestPOSTHandler)

	// header filtering administration routes
	attachHandler(http.MethodGet, HeaderAllowsPathWithID, m.HeaderFilterAllowGET)
	attachHandler(http.MethodGet, HeaderBlocksPathWithID, m.HeaderFilterBlockGET)
	attachHandler(http.MethodGet, HeaderAllowsPath, m.HeaderFilterAllowsGET)
	attachHandler(http.MethodGet, HeaderBlocksPath, m.HeaderFilterBlocksGET)
	attachHandler(http.MethodPost, HeaderAllowsPath, m.HeaderFilterAllowPOST)
	attachHandler(http.MethodPost, HeaderBlocksPath, m.HeaderFilterBlockPOST)
	attachHandler(http.MethodDelete, HeaderAllowsPathWithID, m.HeaderFilterAllowDELETE)
	attachHandler(http.MethodDelete, HeaderBlocksPathWithID, m.HeaderFilterBlockDELETE)

	// domain maintenance stuff
	attachHandler(http.MethodPost, DomainKeysExpirePath, m.DomainKeysExpirePOSTHandler)

	// accounts stuff
	attachHandler(http.MethodGet, AccountsV1Path, m.AccountsGETV1Handler)
	attachHandler(http.MethodGet, AccountsV2Path, m.AccountsGETV2Handler)
	attachHandler(http.MethodGet, AccountsPathWithID, m.AccountGETHandler)
	attachHandler(http.MethodPost, AccountsActionPath, m.AccountActionPOSTHandler)
	attachHandler(http.MethodPost, AccountsApprovePath, m.AccountApprovePOSTHandler)
	attachHandler(http.MethodPost, AccountsRejectPath, m.AccountRejectPOSTHandler)

	// media stuff
	attachHandler(http.MethodPost, MediaCleanupPath, m.MediaCleanupPOSTHandler)
	attachHandler(http.MethodPost, MediaPurgePath, m.MediaPurgePOSTHandler)
	attachHandler(http.MethodPost, MediaRefetchPath, m.MediaRefetchPOSTHandler)

	// reports stuff
	attachHandler(http.MethodGet, ReportsPath, m.ReportsGETHandler)
	attachHandler(http.MethodGet, ReportsPathWithID, m.ReportGETHandler)
	attachHandler(http.MethodPost, ReportsResolvePath, m.ReportResolvePOSTHandler)

	// email stuff
	attachHandler(http.MethodPost, EmailTestPath, m.EmailTestPOSTHandler)

	// instance rules stuff
	attachHandler(http.MethodGet, InstanceRulesPath, m.RulesGETHandler)
	attachHandler(http.MethodGet, InstanceRulesPathWithID, m.RuleGETHandler)
	attachHandler(http.MethodPost, InstanceRulesPath, m.RulePOSTHandler)
	attachHandler(http.MethodPatch, InstanceRulesPathWithID, m.RulePATCHHandler)
	attachHandler(http.MethodDelete, InstanceRulesPathWithID, m.RuleDELETEHandler)

	// instances stuff
	attachHandler(http.MethodGet, InstancesPath, m.InstancesGETHandler)
	attachHandler(http.MethodGet, InstancesPathWithID, m.InstanceGETHandler)
	attachHandler(http.MethodPost, InstanceClearDeliveryErrorsPath, m.InstanceClearDeliveryErrorsPOSTHandler)
	attachHandler(http.MethodPost, QuoteRequestRetryPath, m.QuoteRequestRetryPOSTHandler)

	// relays stuff
	attachHandler(http.MethodGet, RelaySubscriptionsPath, m.RelaySubscriptionsGETHandler)
	attachHandler(http.MethodGet, RelaySubscriptionsPathWithID, m.RelaySubscriptionGETHandler)
	attachHandler(http.MethodPost, RelaySubscriptionsPath, m.RelaySubscriptionPOSTHandler)
	attachHandler(http.MethodPut, RelaySubscriptionsPathWithID, m.RelaySubscriptionPUTHandler)
	attachHandler(http.MethodDelete, RelaySubscriptionsPathWithID, m.RelaySubscriptionDELETEHandler)
	attachHandler(http.MethodPost, RelaySubscriptionMatchersPath, m.RelaySubscriptionMatcherPOSTHandler)
	attachHandler(http.MethodDelete, RelaySubscriptionMatchersPathWithMatcherID, m.RelaySubscriptionMatcherDELETEHandler)
	attachHandler(http.MethodPut, RelaySubscriptionMatchersPathWithMatcherID, m.RelaySubscriptionMatcherPUTHandler)
}
