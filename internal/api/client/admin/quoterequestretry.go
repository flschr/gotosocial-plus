// GoToSocial
// SPDX-License-Identifier: AGPL-3.0-or-later

package admin

import (
	"net/http"
	"time"

	apiutil "code.superseriousbusiness.org/gotosocial/internal/api/util"
	"code.superseriousbusiness.org/gotosocial/internal/gtserror"
	"github.com/gin-gonic/gin"
)

// QuoteRequestRetryPOSTHandler swagger:operation POST /api/v1/admin/quote_requests/{id}/retry admin adminQuoteRequestRetry
//
// Queue an existing pending outbound quote request.
//
// A 202 response acknowledges local queuing. The remote instance must still
// authorize the quote. The existing ActivityPub and post IDs are retained.
//
//	---
//	produces:
//	- application/json
//	parameters:
//	- name: id
//	  in: path
//	  required: true
//	  type: string
//	  description: The existing interaction request ID.
//	security:
//	- OAuth2 Bearer:
//	  - admin:write:instances
//	responses:
//		'202':
//			description: Quote request queued.
//		'400':
//			description: Invalid interaction request ID.
//			schema:
//				"$ref": "#/definitions/error"
//		'401':
//			description: Unauthorized.
//			schema:
//				"$ref": "#/definitions/error"
//		'403':
//			description: Forbidden.
//			schema:
//				"$ref": "#/definitions/error"
//		'404':
//			description: Interaction request not found.
//			schema:
//				"$ref": "#/definitions/error"
//		'409':
//			description: Request is ineligible or was queued for retry within the last minute.
//			schema:
//				"$ref": "#/definitions/error"
//		'500':
//			description: Could not queue the request.
//			schema:
//				"$ref": "#/definitions/error"
func (m *Module) QuoteRequestRetryPOSTHandler(c *gin.Context) {
	const cooldown = time.Minute

	authed, errWithCode := apiutil.TokenAuth(c, true, true, true, true, apiutil.ScopeAdminWriteInstances)
	if errWithCode != nil {
		apiutil.ErrorHandler(c, errWithCode, m.processor.InstanceGetV1)
		return
	}
	if !*authed.User.Admin {
		apiutil.ErrorHandler(c, gtserror.NewErrorForbidden(gtserror.New("admin required")), m.processor.InstanceGetV1)
		return
	}
	if authed.Account.IsMoving() {
		apiutil.ForbiddenAfterMove(c)
		return
	}

	id, errWithCode := apiutil.ParseID(c.Param(apiutil.IDKey))
	if errWithCode != nil {
		apiutil.ErrorHandler(c, errWithCode, m.processor.InstanceGetV1)
		return
	}
	unlock := m.state.ProcessingLocks.Lock("admin-quote-retry:" + id)
	defer unlock()
	if last, ok := m.quoteRetries.Get(id); ok && time.Since(last) < cooldown {
		err := gtserror.New("quote retry already queued within the last minute")
		apiutil.ErrorHandler(c, gtserror.NewErrorConflict(err, err.Error()), m.processor.InstanceGetV1)
		return
	}
	if err := m.processor.Workers().RetryQuoteRequest(c.Request.Context(), id); err != nil {
		apiutil.ErrorHandler(c, err, m.processor.InstanceGetV1)
		return
	}
	m.quoteRetries.Set(id, time.Now())
	c.Status(http.StatusAccepted)
}
