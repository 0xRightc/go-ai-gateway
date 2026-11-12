package goroutine

import (
	"context"
	"fmt"
	"runtime/debug"
)

type TaskName string

const (
	RecordTask TaskName = "record"
	UsageTask  TaskName = "usage"
)

type ResultTask struct {
	Name TaskName
	Err  error
}

func SafeGo[FT any](ch chan<- ResultTask, ctx context.Context, fn func(context.Context, *FT) error, dto *FT, name TaskName) {
	go func() {
		var err error
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("task[%s] SafeGo panic: %v, stack: %s", name, p, string(debug.Stack()))
			}

			ch <- ResultTask{Name: name, Err: err}
		}()

		err = fn(ctx, dto)

	}()
}
