// GoToSocial
// SPDX-License-Identifier: AGPL-3.0-or-later

package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"code.superseriousbusiness.org/gotosocial/internal/api/client/admin"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gotosocial/internal/oauth"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/suite"
)

type QuoteRequestRetryTestSuite struct {
	AdminStandardTestSuite
}

func (s *QuoteRequestRetryTestSuite) TestPendingQuoteCanBeRetriedOnce() {
	ctx := context.Background()
	quote := s.testStatuses["local_account_1_status_1"]
	target := s.testStatuses["remote_account_1_status_1"]
	quote.QuoteID = target.ID
	quote.QuoteURI = target.URI
	quote.QuoteAccountID = target.AccountID
	s.Require().NoError(s.state.DB.UpdateStatus(ctx, quote, "quote_id", "quote_uri", "quote_account_id"))

	const id = "01K4STEH5NWAXBZ4TFNGQQQ985"
	polite := true
	req := &gtsmodel.InteractionRequest{
		ID:                    id,
		TargetStatusID:        target.ID,
		TargetAccountID:       target.AccountID,
		InteractingAccountID:  quote.AccountID,
		InteractionRequestURI: quote.AccountURI + "/quote_requests/" + id,
		InteractionURI:        quote.URI,
		InteractionType:       gtsmodel.InteractionQuote,
		Polite:                &polite,
	}
	s.Require().NoError(s.state.DB.PutInteractionRequest(ctx, req))

	s.Equal(http.StatusAccepted, s.retry(id, true).Code)
	s.Equal(http.StatusConflict, s.retry(id, true).Code)

	delivery, ok := s.state.Workers.Delivery.Queue.Pop()
	s.Require().True(ok, "the original activity should be in the delivery queue")
	body, err := delivery.Request.GetBody()
	s.Require().NoError(err)
	defer body.Close()
	var activity struct {
		ID         string `json:"id"`
		Instrument struct {
			ID string `json:"id"`
		} `json:"instrument"`
	}
	s.Require().NoError(json.NewDecoder(body).Decode(&activity))
	s.Equal(req.InteractionRequestURI, activity.ID)
	s.Equal(quote.URI, activity.Instrument.ID)
	_, duplicate := s.state.Workers.Delivery.Queue.Pop()
	s.False(duplicate, "a second retry within the cooldown must not queue a duplicate")

	stored, err := s.state.DB.GetInteractionRequestByID(ctx, id)
	s.Require().NoError(err)
	s.True(stored.IsPending())
	s.Equal(req.InteractionRequestURI, stored.InteractionRequestURI)
	s.Equal(quote.ID, stored.Quote.ID)
}

func (s *QuoteRequestRetryTestSuite) TestMissingQuoteAndUnauthorizedCaller() {
	const id = "01K4STEH5NWAXBZ4TFNGQQQ986"
	s.Equal(http.StatusForbidden, s.retry(id, false).Code)
	s.Equal(http.StatusNotFound, s.retry(id, true).Code)
}

func (s *QuoteRequestRetryTestSuite) retry(id string, isAdmin bool) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	ctx := s.newContext(response, http.MethodPost, nil, admin.QuoteRequestRetryPath, "")
	ctx.Request.Method = http.MethodPost
	ctx.Params = gin.Params{{Key: "id", Value: id}}
	if !isAdmin {
		user := *s.testUsers["admin_account"]
		user.Admin = new(bool)
		ctx.Set(oauth.SessionAuthorizedUser, &user)
	}
	s.adminModule.QuoteRequestRetryPOSTHandler(ctx)
	ctx.Writer.WriteHeaderNow()
	return response
}

func TestQuoteRequestRetryTestSuite(t *testing.T) {
	suite.Run(t, &QuoteRequestRetryTestSuite{})
}
