package sqlite_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/suite"

	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/notifications"
	db "github.com/pohcee/procy-server/server/notifications/repository/sqlite"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

type CleanerTestSuite struct {
	suite.Suite
	repository notifications.Repository
	db         *sqlx.DB
	logger     *logger.Logger
}

func (suite *CleanerTestSuite) SetupTest() {
	var err error
	suite.db, err = sqlite.New(":memory:", db.Migrations, sqlite.DataSourceOptions{})
	suite.NoError(err)
	suite.repository = db.NewRepository(suite.db, testLog)
	suite.logger = logger.NewLogger("notifications", logger.NewLogOutput(""), logger.LogLevelInfo)
}

func (suite *CleanerTestSuite) TestCleanerCleansNothingWhenNothing() {
	repository := db.NewRepository(suite.db, testLog)
	c := db.StartCleaner(ctxFor(tenant.Default), suite.logger, repository, time.Second, time.Second)
	defer c.Close()

	suite.expectNotifications(0)
}

func (suite *CleanerTestSuite) TestCleanerCleansNothingWhenEverythingIsFresh() {
	suite.createNewNotification()

	c := suite.startCleaner()
	defer c.Close()

	suite.expectNotifications(1)
}

func (suite *CleanerTestSuite) TestCleanerCleansOldNotificationsAfterStart() {
	suite.makeOldNotification()
	suite.createNewNotification()

	c := suite.startCleaner()
	defer c.Close()

	// wait for first initial cleanup to start
	time.Sleep(time.Millisecond * 100)

	suite.expectNotifications(1)

}

func (suite *CleanerTestSuite) TestCleanerCleansOldNotificationsAfterTimeout() {
	suite.createNewNotification()

	c := suite.startCleaner()
	defer c.Close()

	// wait for notification to get old and for cleaner to garbage collect
	time.Sleep(time.Second + time.Millisecond*100)

	suite.expectNotifications(0)

}

func (suite *CleanerTestSuite) createNewNotification() {
	suite.NoError(suite.repository.SetDone(ctxFor(tenant.Default), GenerateNotification(), ""))
}

func (suite *CleanerTestSuite) TestCleanerCloses() {
	suite.createNewNotification()

	c := suite.startCleaner()
	_ = c.Close()

	// wait longer then cleaning interval to confirm that message was not deleted hence cleaner must be closed
	time.Sleep(time.Second * 2)

	suite.expectNotifications(1)
}

func TestCleanerTestSuite(t *testing.T) {
	suite.Run(t, new(CleanerTestSuite))
}

func (suite *CleanerTestSuite) startCleaner() db.Closeable {
	repository := db.NewRepository(suite.db, testLog)
	c := db.StartCleaner(ctxFor(tenant.Default), suite.logger, repository, time.Second, time.Second)
	return c
}

func (suite *CleanerTestSuite) makeOldNotification() {
	suite.NoError(suite.repository.SetDone(ctxFor(tenant.Default), GenerateNotification(), ""))
	time.Sleep(time.Second * 1)
}

func (suite *CleanerTestSuite) expectNotifications(count int) {
	all, err := suite.repository.List(ctxFor(tenant.Default), nil)
	suite.NoError(err)
	suite.Len(all, count)
}

// TestStartCleanerAcceptsExportedRepository checks that callers outside this package can hold the repository in a
// variable of an exported type and hand it to StartCleaner.
func TestStartCleanerAcceptsExportedRepository(t *testing.T) {
	conn, err := sqlite.New(":memory:", db.Migrations, sqlite.DataSourceOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var r *db.Repository = db.NewRepository(conn, testLog)
	var _ notifications.Repository = r
	var _ db.Cleanable = r

	c := db.StartCleaner(ctxFor(tenant.Default), testLog, r, time.Hour, time.Hour)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

type countingRepository struct{ calls atomic.Int32 }

func (r *countingRepository) DeleteBefore(context.Context, time.Time) error {
	r.calls.Add(1)
	return nil
}

func TestCleanerWithoutIntervalRunsOnce(t *testing.T) {
	r := &countingRepository{}
	c := db.StartCleaner(context.Background(), logger.NewLogger("cleaner", logger.LogOutput{}, logger.LogLevelError), r, time.Hour, 0)
	time.Sleep(100 * time.Millisecond)
	if n := r.calls.Load(); n != 1 {
		t.Fatalf("cleaned %d times", n)
	}
	_ = c.Close()
}
