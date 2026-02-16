package handlers

import (
	restate "github.com/restatedev/sdk-go"
)

const countStateKey = "count"

type Counter struct{}

func (c *Counter) Add(ctx restate.ObjectContext, value int64) (int64, error) {
	current, err := restate.Get[int64](ctx, countStateKey)
	if err != nil {
		return 0, err
	}

	newCount := current + value
	restate.Set(ctx, countStateKey, newCount)

	return newCount, nil
}

func (c *Counter) Get(ctx restate.ObjectSharedContext) (int64, error) {
	count, err := restate.Get[int64](ctx, countStateKey)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (c *Counter) Reset(ctx restate.ObjectContext) (restate.Void, error) {
	restate.ClearAll(ctx)
	return restate.Void{}, nil
}
