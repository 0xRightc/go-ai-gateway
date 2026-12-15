package chatflow

import (
	"context"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/goroutine"
	"log/slog"
	"time"
)

func (cf *ChatFlow) SavePersistData() {
	persistData := cf.adapter.GetPersistData()

	ch := make(chan goroutine.ResultTask, 2)
	recordCtx, recordCancel := context.WithTimeout(context.Background(), time.Second*5)
	usageCtx, usageCancel := context.WithTimeout(context.Background(), time.Second*5)

	defer func() {
		recordCancel()
		usageCancel()
	}()

	pending := 1

	if persistData.Record != nil {
		goroutine.SafeGo(ch, recordCtx, cf.appCtx.GormDB.SavePersistData[dbtables.ChatRecord], persistData.Record, goroutine.RecordTask)
		pending++
	}

	goroutine.SafeGo(ch, usageCtx, cf.appCtx.GormDB.SavePersistData[dbtables.UserUsage], persistData.Usage, goroutine.UsageTask)

	recordDone := recordCtx.Done()
	usageDone := usageCtx.Done()
	if pending == 1 {
		recordDone = nil
	}

	for pending != 0 {
		select {
		case result := <-ch:
			if result.Err != nil {
				slog.Error("database persistence task failed", "provider", cf.dto.Provider, "error", result.Err.Error())
			}

			switch result.Name {
			case goroutine.RecordTask:
				if recordDone == nil {
					continue
				}

				pending--
				recordDone = nil

			case goroutine.UsageTask:
				if usageDone == nil {
					continue
				}

				pending--
				usageDone = nil
			}

		case <-recordDone:
			pending--
			recordDone = nil
			slog.Warn(
				"database persistence task terminated",
				"task", goroutine.RecordTask,
				"provider", cf.dto.Provider,
				"reason", recordCtx.Err(),
			)

		case <-usageDone:
			pending--
			usageDone = nil
			slog.Warn(
				"database persistence task terminated",
				"task", goroutine.UsageTask,
				"provider", cf.dto.Provider,
				"reason", usageCtx.Err(),
			)
		}
	}
}
