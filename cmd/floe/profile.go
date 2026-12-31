package main

import (
	"context"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/profile"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/stage"
)

func recordAs(process string) remote.Record {
	return func(ctx context.Context, dir string, d time.Duration) stage.Recording {
		return profile.Record(ctx, dir, process, d)
	}
}

func recordProfiles(dir string, d time.Duration) ([]stage.Recording, error) {
	client, err := dialServer(serverPlace(), giveUp)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	return client.RecordProfiles(dir, d)
}
