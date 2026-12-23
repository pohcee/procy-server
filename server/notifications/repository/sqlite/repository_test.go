package sqlite_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/notifications"
	repo "github.com/pohcee/procy-server/server/notifications/repository/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

var problemIdentifiable = refs.GenerateIdentifiable("Problem")

var testLog = logger.NewLogger("client", logger.LogOutput{File: os.Stdout}, logger.LogLevelDebug)

type RepositoryTestSuite struct {
	suite.Suite
	repository notifications.Repository
}

func (suite *RepositoryTestSuite) SetupTest() {
	db, err := sqlite.New(":memory:", repo.Migrations, sqlite.DataSourceOptions{})
	suite.NoError(err)

	suite.repository = repo.NewRepository(db, testLog)
}

func (suite *RepositoryTestSuite) TestRepositoryEmptyListIsEmpty() {
	items, err := suite.repository.List(ctxFor(tenant.Default), nil)
	suite.NoError(err)
	suite.Len(items, 0)
}

func (suite *RepositoryTestSuite) TestRepositoryNotificationDoesNotExist() {
	_, found, err := suite.repository.Details(ctxFor(tenant.Default), "not-found")
	suite.NoError(err)
	suite.False(found)
}

func (suite *RepositoryTestSuite) TestRepositoryNotificationDone() {
	notificationQueued := suite.CreateNotification()

	notification := notificationQueued

	notification.State = notifications.ProcessingStateDone
	notification.Out = "out"

	suite.NoError(suite.repository.SetDone(ctxFor(tenant.Default), notificationQueued, "out"))

	retrieved, found, err := suite.repository.Details(ctxFor(tenant.Default), notification.ID.ID())
	suite.NoError(err)
	suite.True(found)
	suite.Equal(notification, retrieved)
}

func (suite *RepositoryTestSuite) TestRepositoryNotificationError() {
	notificationQueued := suite.CreateNotification()

	notification := notificationQueued

	notification.State = notifications.ProcessingStateError
	notification.Out = "test-out"
	notification.Err = "test-err"

	suite.NoError(suite.repository.SetError(ctxFor(tenant.Default), notificationQueued, "test-out", "test-err"))

	retrieved, found, err := suite.repository.Details(ctxFor(tenant.Default), notification.ID.ID())
	suite.NoError(err)
	suite.True(found)
	suite.Equal(notification, retrieved)
}

func (suite *RepositoryTestSuite) TestRepositoryOutTrimming() {
	notificationQueued := suite.CreateNotification()

	length := 10000

	longOut := strings.Repeat("t", length)
	suite.NoError(suite.repository.SetError(ctxFor(tenant.Default), notificationQueued, longOut, longOut))

	retrieved, found, err := suite.repository.Details(ctxFor(tenant.Default), notificationQueued.ID.ID())
	suite.NoError(err)
	suite.True(found)
	suite.Less(len(retrieved.Out), length)
	suite.Less(len(retrieved.Err), length)
}

// An out or error longer than the queue size but within the stored limit is kept whole.
func (suite *RepositoryTestSuite) TestRepositoryOutWithinLimitIsKept() {
	notificationQueued := suite.CreateNotification()

	out := strings.Repeat("t", repo.MaxOutAndErrorSize-500)
	suite.NoError(suite.repository.SetError(ctxFor(tenant.Default), notificationQueued, out, out))

	retrieved, found, err := suite.repository.Details(ctxFor(tenant.Default), notificationQueued.ID.ID())
	suite.NoError(err)
	suite.True(found)
	suite.Equal(out, retrieved.Out)
	suite.Equal(out, retrieved.Err)
}

func (suite *RepositoryTestSuite) TestRepositoryNotificationList() {

	notification1 := suite.CreateNotification()
	_ = suite.repository.SetDone(ctxFor(tenant.Default), notification1, "out")

	notification2 := suite.CreateNotification()
	_ = suite.repository.SetError(ctxFor(tenant.Default), notification2, "test-out", "test-err")

	list, err := suite.repository.List(ctxFor(tenant.Default), nil)
	suite.NoError(err)
	suite.Equal(list, []notifications.NotificationSummary{{
		State:          notifications.ProcessingStateError,
		NotificationID: notification2.ID.ID(),
		Transport:      notification2.Data.Target,
		Timestamp:      list[1].Timestamp,
		Out:            "test-out",
		Err:            "test-err",
	}, {
		State:          notifications.ProcessingStateDone,
		NotificationID: notification1.ID.ID(),
		Transport:      notification1.Data.Target,
		Timestamp:      list[0].Timestamp,
		Out:            "out",
		Err:            "",
	}})
}

func (suite *RepositoryTestSuite) TestRepositoryNotificationStream() {
	notification := suite.CreateNotification()

	stream := suite.repository.NotificationStream(notifications.TargetScript)

	retrieved := <-stream

	suite.Equal(notification, retrieved)
}

func (suite *RepositoryTestSuite) TestRepositoryRejectNewNotificationsWhenCloseToFullChannel() {
	for i := 0; i < repo.MaxNotificationsQueue; i++ {
		identifiable := refs.GenerateIdentifiable(notifications.NotificationType)
		details := notifications.NotificationDetails{
			RefID: problemIdentifiable,
			Data: notifications.NotificationData{
				ContentType: notifications.ContentTypeTextHTML,
				Target:      "test-target",
				Subject:     "test-subject",
				Content:     "test-content",
			},
			State:  notifications.ProcessingStateQueued,
			ID:     identifiable,
			Out:    "test-out",
			Target: "script",
		}
		err := suite.repository.Create(ctxFor(tenant.Default), details)
		if err != nil {
			if i > repo.MaxNotificationsQueue*0.5 {
				suite.ErrorContains(err, "rejected")
				return
			}
			suite.NoError(err)
		}
	}
	suite.Fail("should reject when too many notifications wait")
}

func (suite *RepositoryTestSuite) CreateNotification() notifications.NotificationDetails {
	details := GenerateNotification()
	err := suite.repository.Create(ctxFor(tenant.Default), details)
	suite.NoError(err)
	details.Tenant = tenant.Default // stamped by Create
	return details
}

func GenerateNotification() notifications.NotificationDetails {
	identifiable := refs.GenerateIdentifiable(notifications.NotificationType)
	details := notifications.NotificationDetails{
		RefID: problemIdentifiable,
		Data: notifications.NotificationData{
			ContentType: notifications.ContentTypeTextHTML,
			Target:      "test-target",
			Subject:     "test-subject",
			Content:     "test-content",
		},
		State:  notifications.ProcessingStateQueued,
		ID:     identifiable,
		Out:    "",
		Err:    "",
		Target: "script",
	}
	return details
}

// A device process that stopped closed it twice and panicked.
func (suite *RepositoryTestSuite) TestCloseTwice() {
	suite.NoError(suite.repository.Close())
	suite.NoError(suite.repository.Close())
}

func TestRepositoryTestSuite(t *testing.T) {
	suite.Run(t, new(RepositoryTestSuite))
}
