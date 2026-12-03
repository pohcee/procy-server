package notifications_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	smtpmock "github.com/mocktools/go-smtp-mock/v2"
	"github.com/stretchr/testify/suite"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/server/notifications/channels/scriptRunner"
	notificationsrepo "github.com/pohcee/procy-server/server/notifications/repository/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/simpleops"
	"github.com/pohcee/procy-server/share/tenant"
)

var testLog = logger.NewLogger("client", logger.LogOutput{File: os.Stdout}, logger.LogLevelDebug)

type NotificationsIntegrationTestSuite struct {
	suite.Suite
	dispatcher     notifications.Dispatcher
	store          notifications.Repository
	server         *smtpmock.Server
	runner         notifications.Processor
	mailConsumer   notifications.Consumer
	scriptConsumer notifications.Consumer
}

func (suite *NotificationsIntegrationTestSuite) SetupTest() {
	db, err := sqlite.New(":memory:", notificationsrepo.Migrations, sqlite.DataSourceOptions{})
	suite.NoError(err)
	suite.store = notificationsrepo.NewRepository(db, testLog)
	suite.dispatcher = notifications.NewDispatcher(suite.store)
	suite.server = smtpmock.New(smtpmock.ConfigurationAttr{
		//LogToStdout:              true, // for debugging (especially connection)
		//LogServerActivity:        true, // for debugging (especially connection)
		MultipleMessageReceiving: true,
		// PortNumber:               33334, // randomly generated
	})

	if err := suite.server.Start(); err != nil {
		fmt.Println(err)
	}

	suite.mailConsumer = rmailer.NewConsumer(rmailer.NewRMailer(rmailer.Config{
		Host:     "localhost",
		Port:     suite.server.PortNumber(),
		Domain:   "example.com",
		From:     "test@example.com",
		TLS:      false,
		AuthType: rmailer.AuthTypeNone,
		NoNoop:   true,
	}, testLog), testLog)

	dir, err := os.Getwd()
	suite.NoError(err)

	suite.scriptConsumer = scriptRunner.NewConsumer(testLog, dir)

	suite.runner = notifications.NewProcessor(logger.NewLogger("notifications", logger.NewLogOutput("out.log"), logger.LogLevelInfo), suite.store, suite.mailConsumer, suite.scriptConsumer)

}

type ScriptIO struct {
	Recipients []string `json:"recipients"`
	Data       string   `json:"data"`
}

func (suite *NotificationsIntegrationTestSuite) TestDispatcherCreatesNotification() {
	notification := notifications.NotificationData{
		Target:      "smtp",
		Recipients:  []string{"stefan.tester@example.com"},
		Subject:     "test-subject",
		Content:     "test-content-mail",
		ContentType: notifications.ContentTypeTextHTML,
	}
	mail, err := suite.dispatcher.Dispatch(tenant.WithID(context.Background(), tenant.Default), problemIdentifiable, notification)
	suite.NoError(err)

	notification = notifications.NotificationData{
		Target:      "./test.sh",
		Recipients:  []string{"r1@example.com", "somethin323-55@test.co"},
		Subject:     "test-subject",
		Content:     "test-content",
		ContentType: notifications.ContentTypeTextPlain,
	}
	d, err := suite.dispatcher.Dispatch(tenant.WithID(context.Background(), tenant.Default), problemIdentifiable, notification)
	suite.NoError(err)
	// Both are delivered in the background: wait until both are processed (the script has exited, the mail is
	// sent) instead of a fixed sleep, which flaked on CI. Polling the store, not the SMTP mock, which races.
	ctx := tenant.WithID(context.Background(), tenant.Default)
	for _, id := range []string{mail.ID(), d.ID()} {
		suite.Eventually(func() bool {
			details, found, err := suite.store.Details(ctx, id)
			return err == nil && found &&
				(details.State == notifications.ProcessingStateDone || details.State == notifications.ProcessingStateError)
		}, 10*time.Second, 10*time.Millisecond, "notification %s processed", id)
	}
	suite.T().Log(suite.store.Details(tenant.WithID(context.Background(), tenant.Default), d.ID()))

	suite.ExpectedMessages(1)
	// suite.ExpectMessage(notification.Recipients, notification.Subject, string(notification.ContentType), notification.Content)

	in := ScriptIO{
		Recipients: []string{"r1@example.com", "somethin323-55@test.co"},
		Data:       "test-content",
	}

	out, err := simpleops.ReadJSONFileIntoStruct[ScriptIO]("out.json")
	suite.NoError(err)
	suite.Equal(in, out)
}

func (suite *NotificationsIntegrationTestSuite) ExpectedMessages(count int) bool {
	return suite.Len(suite.server.Messages(), count)
}

func (suite *NotificationsIntegrationTestSuite) ExpectMessage(to []string, subject string, contentType string, content string) {
	if !suite.ExpectedMessages(1) {
		return
	}
	receivedMail := rmailer.ReceivedMail{Message: suite.server.Messages()[0]}

	suite.Equal(to, receivedMail.GetTo())

	suite.Equal(subject, receivedMail.GetSubject())

	suite.Equal(contentType, receivedMail.GetContentType())

	suite.Equal(content, receivedMail.GetContent())

}

func TestNotificationsIntegrationTestSuite(t *testing.T) {
	suite.Run(t, new(NotificationsIntegrationTestSuite))
}
