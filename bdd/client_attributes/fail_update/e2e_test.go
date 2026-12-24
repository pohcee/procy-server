package client_labels_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/pohcee/procy-server/bdd/helpers"
)

type TagsAndLabels struct {
	Tags   []string          `json:"tags"`
	Labels map[string]string `json:"labels"`
}
type ID struct {
	ID string `json:"id"`
}

type Rsp struct {
	Data []TagsAndLabels `json:"data"`
}

type RspID struct {
	Data []ID `json:"data"`
}

const apiHost = "http://localhost:4013"

type FailUpdateAttributesTestSuite struct {
	suite.Suite
	serverProcess *exec.Cmd
	clientProcess *exec.Cmd
	ctx           context.Context
	clientID      string
}

func (suite *FailUpdateAttributesTestSuite) SetupSuite() {
	helpers.CleanUp(suite.T(), "./rc-test-resurces", "./rd-test-resources")
	suite.ctx = context.Background()
	ctx, cancel := context.WithTimeout(suite.ctx, time.Minute*5)
	defer cancel()
	suite.serverProcess, suite.clientProcess = helpers.StartClientAndServerAndWaitForConnection(ctx, suite.T(), helpers.FindProjectRoot(suite.T()))

	suite.clientID = helpers.CallURL[RspID](&suite.Suite, apiHost+"/api/v1/clients?fields[clients]=id").Data[0].ID

}

func (suite *FailUpdateAttributesTestSuite) TearDownSuite() {
	helpers.LogAndIgnore(helpers.Kill(suite.clientProcess))
	helpers.LogAndIgnore(helpers.Kill(suite.serverProcess))
}

type Attributes struct {
	Tags   []string          `json:"tags"`
	Labels map[string]string `json:"labels"`
}

// The client has no attributes file to write them to: the server keeps the change anyway (it keeps tags and labels),
// and the client just doesn't take it.
func (suite *FailUpdateAttributesTestSuite) TestClientAttributesAreKeptByTheServer() {

	requestURL := fmt.Sprintf(apiHost+"/api/v1/clients/%v/attributes", suite.clientID)

	data, err := json.Marshal(Attributes{Tags: []string{"kept"}, Labels: map[string]string{"site": "lab-1"}})
	suite.NoError(err)

	helpers.CheckOperationHTTPStatus(&suite.Suite, requestURL, http.MethodPut, data, http.StatusOK)

	suite.ExpectAnswer(apiHost+"/api/v1/clients?fields[clients]=tags,labels",
		[]TagsAndLabels{{Tags: []string{"kept"}, Labels: map[string]string{"site": "lab-1"}}})
}

func (suite *FailUpdateAttributesTestSuite) ExpectAnswer(requestURL string, expected []TagsAndLabels) bool {
	structured := helpers.CallURL[Rsp](&suite.Suite, requestURL)
	return suite.Equal(Rsp{Data: expected}, structured)
}

// In order for 'go test' to run this suite, we need to create
// a normal test function and pass our suite to suite.Run
func TestFailUpdateAttributesTestSuite(t *testing.T) {
	suite.Run(t, new(FailUpdateAttributesTestSuite))
}
